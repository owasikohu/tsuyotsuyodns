import csv
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


class Replay(unittest.TestCase):
    def test_cli(self):
        script = Path(__file__).with_name("watch.py")
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            subprocess.run([sys.executable, script, "label", root, "foreground"], check=True)
            self.assertIn("foreground", (root / "labels.csv").read_text())
            (root / "labels.csv").write_text("0,foreground\n10,paused\n20,background\n25,closed\n30,download\n35,end\n")
            with (root / "samples.csv").open("w") as out:
                w = csv.writer(out)
                w.writerow(["start", "end", "queries", "android_rx", "valid"])
                for i, (q, rx, valid) in enumerate([(1, 200000, 1), (0, 0, 1),
                        (0, 0, 1), (0, "", 0), (1, 200000, 1), (0, 0, 1), (0, 200000, 1)]):
                    w.writerow([i*5, i*5+5, q, rx, valid])
            result = json.loads(subprocess.check_output([sys.executable, script, "eval", root]))
            dns, both = result["dns"], result["dns_rx"]
            self.assertEqual((dns["recall"], dns["false_positive_rate"]), (1, 1))
            self.assertEqual((both["recall"], both["false_positive_rate"]), (.5, .5))
            self.assertEqual(both["missing_s"], 5)
            self.assertEqual(both["duration_bias_s"], 5)
            self.assertEqual(both["switch_delay_s"], [["paused", 5]])


if __name__ == "__main__":
    unittest.main()
