"""Run with Python 3.9+. Session files use the gateway clock."""
import argparse
import csv
import ipaddress
import json
import os
import socket
import socketserver
import struct
import subprocess
import threading
import time
from pathlib import Path

STATES = ("foreground", "paused", "background", "closed", "download", "unknown", "end")
STEP = 5


def collect(args):
    from dnslib import DNSRecord

    lock = threading.Lock()
    events = []
    marker = args.dir / "samples.csv"
    args.dir.mkdir(mode=0o700, parents=True, exist_ok=True)
    ip = ipaddress.IPv4Address(args.phone)
    bind = str(ipaddress.IPv4Address(args.bind))
    if ip == ipaddress.IPv4Address(bind):
        raise ValueError("phone and gateway must differ")

    def wg(field):
        return subprocess.check_output(["wg", "show", args.iface, field], text=True,
                                       timeout=3).strip().splitlines()

    def counter():
        # Dedicated peer: reject ambiguous routing or a shared interface.
        if wg("allowed-ips") != [args.peer + "\t" + str(ip) + "/32"]:
            raise ValueError("expected one dedicated peer with exactly phone/32")
        peer, _, sent = wg("transfer")[0].split()
        if peer != args.peer:
            raise ValueError("peer changed")
        return int(sent)

    def resolve(data):
        request = DNSRecord.parse(data)
        with socket.create_connection(("127.0.0.1", 15353), timeout=3) as upstream:
            upstream.sendall(struct.pack("!H", len(data)) + data)
            with upstream.makefile("rb") as stream:
                length, = struct.unpack("!H", stream.read(2))
                answer = stream.read(length)
        response = DNSRecord.parse(answer)
        if response.header.id != request.header.id:
            raise ValueError("DNS ID mismatch")
        name = str(request.q.qname).lower().rstrip(".")
        if name == "googlevideo.com" or name.endswith(".googlevideo.com"):
            ips = [str(r.rdata) for r in response.rr if r.rtype in (1, 28)]
            with lock:
                events.append((time.time(), name, " ".join(ips)))
        return answer

    class UDP(socketserver.BaseRequestHandler):
        def handle(self):
            data, sock = self.request
            sock.sendto(resolve(data), self.client_address)

    class TCP(socketserver.StreamRequestHandler):
        def handle(self):
            self.request.settimeout(5)
            while header := self.rfile.read(2):
                size, = struct.unpack("!H", header)
                answer = resolve(self.rfile.read(size))
                self.wfile.write(struct.pack("!H", len(answer)) + answer)

    failures = threading.Event()

    class OnlyPhone:
        daemon_threads = True

        def verify_request(self, request, address):
            return address[0] == str(ip)

        def handle_error(self, request, address):
            failures.set()

    class U(OnlyPhone, socketserver.ThreadingUDPServer):
        pass

    class T(OnlyPhone, socketserver.ThreadingTCPServer):
        pass

    os.umask(0o077)
    with U((bind, 53), UDP) as udp, T((bind, 53), TCP) as tcp:
        previous = counter()
        with marker.open("x") as samples, (args.dir / "dns.csv").open("x") as dns:
            writer = csv.writer(samples)
            writer.writerow(["start", "end", "queries", "android_rx", "valid"])
            details = csv.writer(dns)
            details.writerow(["time", "name", "answer_ips"])
            for server in (udp, tcp):
                threading.Thread(target=server.serve_forever, daemon=True).start()
            start = time.time()
            while True:
                time.sleep(STEP)
                try:
                    current = counter()
                except (ValueError, OSError, subprocess.SubprocessError, IndexError):
                    current = None
                with lock:
                    end = time.time()
                    batch = events[:]
                    events.clear()
                valid = (current is not None and previous is not None and current >= previous
                         and 0 < end - start <= 2 * STEP and not failures.is_set())
                failures.clear()
                writer.writerow([start, end, len(batch), current - previous if valid else "", int(valid)])
                details.writerows(batch)
                samples.flush()
                dns.flush()
                start, previous = end, current


def evaluate(directory, recent, rate):
    with (directory / "labels.csv").open() as f:
        marks = [(float(t), state) for t, state in csv.reader(f)]
    if len(marks) < 2 or marks[-1][1] != "end" or any(
        a >= b or s not in STATES[:-1] for (a, s), (b, _) in zip(marks, marks[1:])
    ):
        raise ValueError("expected chronological labels ending with end")
    bins = []
    last = previous = None
    with (directory / "samples.csv").open() as f:
        for row in csv.DictReader(f):
            a, b = float(row["start"]), float(row["end"])
            if b <= a or (previous is not None and a < previous):
                raise ValueError("invalid sample order")
            if previous != a or row["valid"] != "1":
                last = None
            previous = b
            if row["valid"] != "1":
                continue
            if int(row["queries"]):
                last = b
            hit = last is not None and b-last <= recent
            bins.append((a, b, hit, hit and int(row["android_rx"])/(b-a) >= rate))
    results = {}
    for ix, name in enumerate(("dns", "dns_rx"), 2):
        tp = fp = pos = neg = missing = 0
        delays = []
        by_state = {}
        for i, ((start, state), (end, _)) in enumerate(zip(marks, marks[1:])):
            if state == "unknown":
                continue
            truth = state == "foreground"
            covered = positive = 0
            delay = None
            continuous = start
            for sample in bins:
                a, b, pred = sample[0], sample[1], sample[ix]
                overlap = min(b, end) - max(a, start)
                if overlap <= 0:
                    continue
                covered += overlap
                positive += overlap * pred
                if a <= continuous:
                    continuous = b
                    if delay is None and pred == truth and b <= end:
                        delay = b-start
            if i and marks[i-1][1] != "unknown" and (marks[i-1][1] == "foreground") != truth:
                delays.append([state, delay])
            if truth:
                tp += positive
                pos += covered
            else:
                fp += positive
                neg += covered
            missing += end-start-covered
            group = by_state.setdefault(state, [0, 0])
            group[0] += positive
            group[1] += covered
        results[name] = dict(recall=tp/pos if pos else None, false_positive_rate=fp/neg if neg else None,
                             missed_s=pos-tp, false_positive_s=fp, duration_bias_s=tp+fp-pos,
                             disagreement_s=pos-tp+fp, missing_s=missing, switch_delay_s=delays,
                             positive_and_observed_s_by_state=by_state)
    return results


def main():
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest="cmd", required=True)
    c = sub.add_parser("collect")
    c.add_argument("dir", type=Path)
    for key in ("bind", "phone", "iface", "peer"):
        c.add_argument("--"+key, required=True)
    label = sub.add_parser("label")
    label.add_argument("dir", type=Path)
    label.add_argument("state", choices=STATES)
    e = sub.add_parser("eval")
    e.add_argument("dir", type=Path)
    e.add_argument("--recent", type=float, default=30)
    e.add_argument("--rate", type=float, default=32768)
    args = parser.parse_args()
    if args.cmd == "collect":
        collect(args)
    elif args.cmd == "label":
        os.umask(0o077)
        with (args.dir / "labels.csv").open("a") as f:
            csv.writer(f).writerow([time.time(), args.state])
    else:
        print(json.dumps(evaluate(args.dir, args.recent, args.rate), indent=2))


if __name__ == "__main__":
    main()
