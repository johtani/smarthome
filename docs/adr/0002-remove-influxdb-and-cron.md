# ADR 0002　センサー定期収集を OTel Collector へ移譲し InfluxDB と Cron を廃止する

## 状態

採用済み。[Issue #264](https://github.com/johtani/smarthome/issues/264) に基づき採用した。

## 背景

従来は `-server` 起動時に Cron スケジューラー（`server/cron/`）を併走させ、SwitchBot の温湿度・バッテリー・CO2 データを10分おきに取得し、InfluxDB への保存と OpenTelemetry メトリクス送信を行っていた。SwitchBot の情報収集を OpenTelemetry Collector 側へ移行したことで本リポジトリ側の送信経路が重複し、さらに Cron で実行していた処理も温湿度記録のみだった。

## 決定

センサーデータの定期収集・保存は OpenTelemetry Collector の責務とし、`smarthome` 本体から InfluxDB クライアント、SwitchBot 温湿度メトリクス送信、および Cron スケジューラー（`server/cron/`）を廃止する。代替として、SwitchBot センサーデータの収集には OpenTelemetry Collector の [`switchbotreceiver`](https://github.com/ymotongpoo/opentelemetry-collector-extra/tree/main/receiver/switchbotreceiver) を利用できる。`smarthome` は CLI・Slack・MCP 経由の操作実行に責務を絞り、`internal/otel/` によるアプリケーション自身の計装（トレース・HTTP メトリクス・ログ）のみを維持する。既存の `config.json` に残る `influxdb` キーや `SMARTHOME_INFLUXDB_*` 環境変数は無視して後方互換性を保つ。

## 得失

`influxdb-client-go` や `gocron` への外部依存と重複送信を解消し、`-server` の起動・保守を単純化できる。一方で、センサー収集の稼働と設定管理は OpenTelemetry Collector 側に依存する。今後 `smarthome` で定期実行ジョブが必要になった場合は、外部スケジューラーの利用またはスケジューラーの再導入を改めて検討する。
