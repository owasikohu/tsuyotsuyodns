# tsuyotsuyodns

アンチドパガキDNS。DNSクエリで自分のデジタル時間を管理するDNSサーバー。

良いサイトは点数を稼ぎ、悪いサイトは点数を失い、1日の利用予算（分）を超えたら自動でブロックされる。今日のスコアがそのまま今日の通信簿になる。

## 仕組み

CoreDNS の自作プラグイン `score` として実装している。転送・キャッシュなどの面白くない部分は CoreDNS の既存プラグインに任せ、プラグインはクエリの判定だけを行う。

```
.:5353 {
    score {          # ← cache より前に置く。全クエリが必ずここを通る
        rules rules.yaml
        state state.json
        http :8080
        block nxdomain
        timezone Asia/Tokyo
    }
    cache 300
    forward . 1.1.1.1 8.8.8.8
}
```

- **時間の数え方**: 1分バケット方式。その1分間にドメインへの問い合わせが1回でもあれば「1分利用」と数える。クエリ回数では数えないので、再読み込み連打でスコアは暴れない
- **スコア**: ドメインごとに `score_per_min`（1分あたりの点数）を設定。良いサイトは +、悪いサイトは −
- **予算ブロック**: `budget_min` を超えたドメインは、その日の残り時間ブロックされる（NXDOMAIN または 0.0.0.0）
- **動的ルール**: rules.yaml は再起動なしで再読み込みされる。`POST /api/unlock` で一時解除もできる
- **状態**: state.json に日次で保存され、日付が変わるとリセットされる

## 使い方

```sh
make build   # CoreDNS v1.15.0 を clone し、score プラグインを組み込んでビルド
make run     # ./tsuyodns -conf Corefile (DNS :5353, ダッシュボード :8080)
dig @127.0.0.1 -p 5353 github.com
curl localhost:8080/api/score
curl -X POST 'localhost:8080/api/unlock?domain=youtube.com&minutes=10'
```

## ルール (rules.yaml)

```yaml
rules:
  - domain: youtube.com   # サブドメインも一致する
    score_per_min: -2
    budget_min: 30        # 1日30分まで。超過で当日ブロック
  - domain: github.com
    score_per_min: 1
    budget_min: 0         # 0 = 無制限
```

複数ルールに一致する場合は最も長いドメイン（例: scholar.google.com > google.com）が優先される。

## 限界

- DNSで見えるのはドメイン名だけ。滞在時間はバケットからの推定で、ページ単位の判別はできない
- ブロックが効くのは次の名前解決から。既存の接続やクライアント側キャッシュ（TTL）は切れない
- ブラウザの DoH を有効にしていると素通りされるので、使う側で切ること

## テスト

```sh
make test
```
