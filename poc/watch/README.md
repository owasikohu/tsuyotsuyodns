# YouTube 前面再生の識別実験

正解は「本人の Android で YouTube 動画が画面に表示され、再生が進んでいる」。視線・注意は測れない。バックグラウンド再生、停止、閉じた状態、別アプリのダウンロードは陰性。実機精度は未測定。

## LMDE での準備

本人専用のテスト用 WG インターフェースと peer を使う。ゲートウェイ側 AllowedIPs は対象 Android の IPv4 /32 一つ。Android は全通信をそのトンネルに通し、DNS をゲートウェイのトンネル IPv4 に設定する。Private DNS、アプリ内 DoH、IPv6 のトンネル外流出がある場合はこの実験で観測できない。測定前に経路と設定を確認する。テスト用 IP の TCP/UDP 53 と loopback の 15353 が空いていること。運用中の DNS は停止しない。

リポジトリ直下で以下を実行。既存のビルドに含まれる cache と forward を使用し、score、遮断、通常の query log は有効にしない。上流 DNS を変える場合は実験用 Corefile のコピーを使う。

```sh
make build
./tsuyodns -conf poc/watch/Corefile
```

別端末ではなく LMDE の別シェルで実行。Python 3、dnslib（Debian パッケージ python3-dnslib）、wireguard-tools が必要。環境に合わせてアドレスとインターフェースを置換する。

```sh
cd poc/watch
IFACE=wg-test
PHONE=10.77.0.2
GW=10.77.0.1
PEER=$(sudo wg show "$IFACE" peers)
D=/var/tmp/youtube-watch-tune-01
sudo /usr/bin/python3 watch.py collect "$D" --iface "$IFACE" --peer "$PEER" --phone "$PHONE" --bind "$GW"
```

収集器は指定端末の DNS だけを応答処理し、CoreDNS に TCP で転送する。保存する DNS は googlevideo.com とそのサブドメインの時刻、問い合わせ名、応答 A/AAAA のみ。ローカルの dns.csv で確認できる。Android 側で新しい動画を開いて名前解決・再生できることと、samples.csv の valid、android_rx、dns.csv の行を確認する。WG のゲートウェイ送信カウンタ差分は端末への合計で、トンネルのオーバーヘッドを含む。生パケット・本文は保存しない。セッションごとに新しいディレクトリを使う。

## 正解と評価

もう一つの LMDE シェルで以下を用意。状態が変化した瞬間に対応する行を実行する。切替ごとに数十秒以上保持し、順序・動画・画質を変えて繰り返す。停止時はバッファが残ったまま、背景時は実際に音声再生を継続、閉じた後は端末を放置する。

```sh
cd poc/watch
D=/var/tmp/youtube-watch-tune-01
mark() { sudo python3 watch.py label "$D" "$1"; }
mark foreground
mark paused
mark background
mark closed
mark download
mark end
sudo python3 watch.py eval "$D" --recent 30 --rate 32768
```

操作や経路を確認できない間は mark unknown、復帰時に状態を再記録。end 後、次のサンプルが書かれてから収集器を Ctrl-C で終了。調整セッションで recent（秒）と rate（バイト/秒）を選び、固定する。別の日または別動画で D=/var/tmp/youtube-watch-eval-01 を両シェルに設定し、収集・ラベル・評価を同じ順で繰り返す。評価ログで閾値を再調整しない。

約5秒区間の終了時に判定。DNS 方式は最後にメディア DNS 応答があった区間から recent 秒以内、併用方式はさらに当該区間の平均受信量が rate 以上。初期値は仮説。応答 IP は監査用で、共有 CDN の IP だけではサービスを識別できない。端末側キャッシュ・接続再利用は再生中の DNS を減らし、先読みは停止中にも名前解決や受信を発生させる。解決器のキャッシュヒットは観測できる。背景再生や最近の DNS と重なった別アプリの大容量通信は併用方式でも陽性になり得る。

recall は観測できた前面再生秒に対する検出割合、false_positive_rate は観測できた陰性秒に対する陽性割合。duration_bias_s は推定時間−正解時間、disagreement_s は取りこぼしと誤検出の合計秒。各区間の判定を区間内に割り当て、手動ラベルとの重なりで秒数を集計する。switch_delay_s は正負切替から最初に新状態と一致するサンプル終了まで。途中欠測または次の切替まで一致しなければ null。すでに一致していても次の判定終了までを計上する。state 別の対は陽性秒、観測秒。missing_s はラベル付きだが測定できなかった秒。カウンタ異常・長い収集停止・観測された DNS 処理失敗は除外する。トンネル迂回や無通信中の切断はカウンタだけでは識別できないため、手動で unknown とする。

## 合成検証

```sh
python3 poc/watch/test_watch.py
```

既知の35秒（うち欠測5秒）について実行入口の結果を照合する。合成ケースの DNS 単独は再現率1・誤検出率1、併用は各0.5。背景再生と別アプリの受信がともに誤検出になるよう設計したデータであり、実機の性能値は未測定。
