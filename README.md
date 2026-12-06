# 家の家電をコマンドラインで操作するためのツール

以下のAPIを利用して家電などを操作するコマンド群。

* [OwnTone API](https://owntone.github.io/owntone-server/json-api/)
* [SwitchBot API](https://github.com/OpenWonderLabs/SwitchBotAPI)
* [Yamaha Extended Control](https://github.com/rsc-dev/pyamaha/blob/master/doc/YXC_API_Spec_Basic_v2.0.pdf)
* [OpenAI Chat Completion API](https://platform.openai.com/docs/api-reference/chat) (または互換API)

## ドキュメント方針

このリポジトリの一次情報は `README.md` を正とします。
[アーキテクチャ概要](./docs/architecture.md)から構成と実装上の規約を確認できます。複数の機能に長く影響する設計判断は、背景・決定・得失・関連 Issue を [ADR](./docs/adr/) に記録します。判断を変更した場合は後継 ADR を作り、以前の記録からリンクします。個別の実験結果と作業経緯は関連する GitHub Issue に残します。
過去の `agent-prompt-*` 系ドキュメントは廃止しました。
 
## 必要な設定

設定ファイルはデフォルトで `./config/` ディレクトリに格納します。
`-config-dir` フラグでディレクトリを変更できます。

```
smarthome -config-dir /path/to/config
```

### config.json

[config/config.json.sample](./config/config.json.sample)を`config.json`に変更して、各種設定を行います。

* owntone.url : 例："http://localhost:3689"
* llm.endpoint : （任意）OpenAI互換APIのエンドポイント（例: "https://api.openai.com/v1/chat/completions"）
* llm.model : （任意）使用するモデル名（例: "gpt-4o"）
* resolver
  * mode : Resolverモード（`legacy` または `dspy`）
  * feedback_enabled : フィードバックイベント出力の有効/無効（`true`/`false`）
  * prompt_version : プロンプト管理用の任意バージョン文字列
  * dspy_endpoint : `mode=dspy` で使用する外部DSPy resolverのHTTPエンドポイント
  * dspy_timeout_seconds : 外部DSPy resolver呼び出しのタイムアウト秒
* yamaha.url : 例："http://IPアドレス"
* influxdb
  * url : 例: "http://IPアドレス:ポート"
  * bucket : 例："バケット名"

> **注意**: トークン・シークレット等の秘匿情報（`switchbot.token`, `switchbot.secret`, `llm.api_key`, `influxdb.token`）は設定ファイルへの記載を非推奨とします。
> 後述の「[環境変数によるシークレットの上書き](#環境変数によるシークレットの上書き)」を使って設定してください。

`llm.endpoint` と `llm.model` は自然言語解決を使う場合のみ設定してください。両方未設定の場合はLLM機能を無効化し、既存のコマンド一致/あいまい一致のみで動作します。

### SwitchbotのデバイスのID

いくつかのデバイスのIDを指定するコマンドを用意しています。
それらのIDは以下のコマンドを実行すると一覧で取得できるので、必要なデバイスのIDをconfigに設定します。

```shell
smarthome device list
```

※デバイスの追加や家電の買い替えの後にIDの追加や入れ替えが必要になります。

### macros.json（マクロ定義）

`macros.json` に複数のアクションをまとめたマクロ（シーケンス）を定義できます。
このファイルは任意で、存在しない場合はスキップされます。

```json
[
  {
    "name": "start meeting",
    "description": "会議開始：音楽停止 → ヤマハ電源ON",
    "shortnames": ["sm"],
    "ignore_error": false,
    "actions": [
      { "type": "owntone_pause" },
      { "type": "yamaha_power_on" }
    ]
  }
]
```

#### 注意：マクロ名の重複

マクロの `name` に既存の組み込みコマンド名、または他のマクロと同じ名前を指定した場合、そのマクロは**スキップ**されます（起動時にwarningログが出力されます）。

```
WARN macro skipped: name already registered macro_name=help
```

組み込みコマンドの一覧は `help` コマンドで確認できます。

#### アクションタイプ一覧

| タイプ | 説明 | パラメータ |
|--------|------|-----------|
| `owntone_pause` | 音楽を一時停止 | - |
| `owntone_play` | 音楽を再生 | - |
| `owntone_clear_queue` | キューをクリア | - |
| `owntone_display_outputs` | 出力デバイスを表示 | `only_selected`: "true"/"false" |
| `yamaha_power_on` | ヤマハ電源ON | - |
| `yamaha_power_off` | ヤマハ電源OFF | - |
| `yamaha_set_input` | 入力切替 | `input`: 入力名 |
| `yamaha_set_volume` | 音量設定 | `volume`: 数値 |
| `yamaha_set_scene` | シーン設定 | `scene`: 数値 |
| `switchbot_send_command` | SwitchBotデバイス操作 | `device_id`, `command`: "turn_on"/"turn_off" |
| `switchbot_execute_scene` | SwitchBotシーン実行 | `scene_id` |
| `wait` | 待機 | `seconds`: 秒数（小数点可） |

`device_id` や `scene_id` には `$LightDeviceID`、`$LightSceneID`、`$AirConditionerID` のように `config.json` の値を参照できます。

付属の `light off` マクロは `$LightAllOffSceneID` で指定したシーンを実行します。`smarthome scene list` で消灯用シーンのIDを確認し、`config.json` の `switchbot.light_all_off_scene_id` に設定してください。


### SlackのSocket Mode

SlackのSocket Modeを利用したサーバー機能も用意しています。
[config/slack.json.sample](./config/slack.json.sample)を`slack.json`に変更して値を設定します。

* debug : デバッグログ出力のtrue/false

> **注意**: `bot_token` および `app_token` は設定ファイルへの記載を非推奨とします。
> 後述の「[環境変数によるシークレットの上書き](#環境変数によるシークレットの上書き)」を使って設定してください。

`smarthome -server`で起動します。
Slackボットに対するメンションのみに対応しています。 
`@slackbot start music`のようにメンションすることでサブコマンドが実行されます。
また、自然言語（例：「エアコンをつけて」）での指示にも対応しており、既存のコマンドに一致しない場合はLLMが意図を解釈して適切なコマンドを実行します。

#### Slash Command対応

SlackのボットのSlash Commandにも対応しています。
Subcommand名をもとに、以下のようにSlash Command名として登録することで、Slackでの呼び出しが楽になります。

* 空白を"-"に
* 先頭に"/"に（Slash Commandが自動的に付与する）

[Slash Commandの詳細についてはSlackの公式ガイドを参考に](https://api.slack.com/interactivity/slash-commands)。

### 環境変数によるシークレットの上書き

設定ファイルに記載したシークレット情報は、以下の環境変数で上書きできます。
環境変数が設定されている場合は、設定ファイルの値より優先されます。

| 環境変数名 | 対応するフィールド |
|---|---|
| `SMARTHOME_SWITCHBOT_TOKEN` | `config.json` の `switchbot.token` |
| `SMARTHOME_SWITCHBOT_SECRET` | `config.json` の `switchbot.secret` |
| `SMARTHOME_LLM_API_KEY` | `config.json` の `llm.api_key` |
| `SMARTHOME_RESOLVER_MODE` | `config.json` の `resolver.mode` (`legacy`/`dspy`) |
| `SMARTHOME_RESOLVER_FEEDBACK_ENABLED` | `config.json` の `resolver.feedback_enabled` |
| `SMARTHOME_RESOLVER_PROMPT_VERSION` | `config.json` の `resolver.prompt_version` |
| `SMARTHOME_RESOLVER_DSPY_ENDPOINT` | `config.json` の `resolver.dspy_endpoint` |
| `SMARTHOME_RESOLVER_DSPY_TIMEOUT_SECONDS` | `config.json` の `resolver.dspy_timeout_seconds` |
| `SMARTHOME_INFLUXDB_TOKEN` | `config.json` の `influxdb.token` |
| `SMARTHOME_SLACK_APP_TOKEN` | `slack.json` の `app_token` |
| `SMARTHOME_SLACK_BOT_TOKEN` | `slack.json` の `bot_token` |

その他の環境変数（URLやタイムアウト等）については [subcommand/config.go](./subcommand/config.go) を参照してください。

`resolver.mode=dspy` の場合は `resolver.dspy_endpoint` にHTTPエンドポイントを指定するとDSPy resolverを優先します。  
DSPy resolver が未設定または失敗した場合は既存の `legacy`（LLM）解決へフォールバックします。

自然言語resolver（DSPy / legacy LLM）の応答は、実行前にcommand定義の引数仕様で検証されます。
必須引数の欠落、未定義の引数、enum外の値、`prefix=` / no-prefix規則への違反がある応答は採用されず、
利用可能な次のresolverへフォールバックします。すべてのresolverが失敗した場合、commandは実行されません。
検証結果はOpenTelemetryの `resolver.args.valid` と `resolver.args.validation_reason` で確認できます。

#### 音楽再生コマンドの解決

自然言語による音楽再生要求は、指定対象の有無でコマンドを使い分けます。

- `search and play`: アーティスト、曲、アルバム、プレイリスト、ジャンルなどを指定した再生
  - 例: 「B'zの曲をかけて」「First Loveを再生して」
  - 音楽検索用 resolver が「テクノかけて」をジャンル単独の指定と判定した場合、OwnTone に登録されたジャンル名と照合します。一致すればそのジャンルの曲を再生します。該当するジャンルがない場合や解釈が曖昧な場合はキューを変更しません。
- `start music`: 対象指定のない再生、またはランダム／シャッフル再生
  - 例: 「音楽をかけて」「適当に何か流して」

DSPyまたはlegacy LLMが、具体的な対象を含む要求を `start music` と解決した場合、実行前の共通ガードが `search and play` へ補正します。明示的な `start music artist` / `start music genre` は補正対象外です。
曲名が引数に入っていればそのまま検索語に使います。`mode:random` のように `mode:` で始まるトークンを含む引数は、`start music` の引数検証で拒否します。

DSPyシグネチャや選択ルールを変更したときは、トレースと評価データでバージョンを識別できるよう `resolver.prompt_version` も更新してください。

### Bitwarden Secrets Manager を使った秘匿情報管理

[Bitwarden Secrets Manager](https://bitwarden.com/products/secrets-manager/) と `bws` CLI を使うことで、トークン等の秘匿情報をサーバー上に平文で保存せずに管理できます。

#### 仕組み

```
Bitwarden Secrets Manager
        ↓ (BWS_ACCESS_TOKEN で認証)
    bws run
        ↓ (SMARTHOME_* を環境変数として展開)
    smarthome server
        ↓ (環境変数オーバーライドで各クライアントに設定)
    SwitchBot / Slack / LLM / InfluxDB ...
```

#### 設定手順

1. Bitwarden Secrets Manager にシークレットを登録（`SMARTHOME_SWITCHBOT_TOKEN` 等のキー名で）
2. Machine Account を作成し、アクセストークン（`BWS_ACCESS_TOKEN`）を取得
3. サーバーに [`bws` CLI](https://bitwarden.com/help/secrets-manager-cli/) をインストール
4. アクセストークンを専用ファイルに保存し、権限を制限:
   - systemd `--user` の場合（推奨）:
   ```bash
   mkdir -p ~/.config/smarthome
   echo "BWS_ACCESS_TOKEN=<your_access_token>" > ~/.config/smarthome/bws.env
   chmod 600 ~/.config/smarthome/bws.env
   ```
   - systemd システムサービス（`--system`）の場合:
   ```bash
   echo "BWS_ACCESS_TOKEN=<your_access_token>" > /etc/smarthome/bws.env
   chmod 600 /etc/smarthome/bws.env
   chown root:root /etc/smarthome/bws.env
   ```
5. systemd service ファイルを設定:
   - systemd `--user` の例:
   ```ini
   [Service]
   EnvironmentFile=%h/.config/smarthome/bws.env
   ExecStart=bws run -- /path/to/smarthome -server
   ExecReload=/bin/kill -HUP $MAINPID
   ```
   - systemd システムサービス（`--system`）の例:
   ```ini
   [Service]
   EnvironmentFile=/etc/smarthome/bws.env
   ExecStart=bws run -- /path/to/smarthome -server
   ExecReload=/bin/kill -HUP $MAINPID
   ```

`bws run` はシークレットを環境変数として展開した状態でコマンドを起動します。
`smarthome` は起動時にこれらの環境変数を読み込み、設定ファイルの値を上書きします。

### 設定の動的読み込み (Hot Reload)

アプリケーション（Slackボット、MCPサーバー、Cronジョブ）の実行中に、設定ファイル（`config.json`、`macros.json`）を編集して反映させることができます。
UNIX系環境では、以下のコマンドを実行して `SIGHUP` シグナルを送信することで再読み込みが行われます。

```bash
kill -HUP <pid>
```

MCPサーバーでは、再読み込みに成功するとマクロの追加・変更・削除が `tools/list` と以後の `tools/call` に反映されます。接続中のクライアントにはツール一覧の変更を通知します。設定の読み込みに失敗した場合は直前の一覧と操作内容を維持します。

#### systemd を使用している場合

systemd でサービス化している場合は、以下のコマンドで再読み込みを行うことができます。

1. **`systemctl reload` を使用する方法** (推奨)
   ユニットファイル（例：`/etc/systemd/system/smarthome.service`）に `ExecReload` が設定されている場合に使用できます。
   ```ini
   [Service]
   ...
   ExecReload=/bin/kill -HUP $MAINPID
   ...
   ```
   設定されている場合は、以下のコマンドを実行します。
   ```bash
   sudo systemctl reload smarthome
   ```

2. **直接シグナルを送る方法**
   ```bash
   sudo systemctl kill -s HUP smarthome
   ```

再読み込みに成功すると、標準エラー出力（または `journalctl -u smarthome`）にログが表示され、新しい設定が即座に反映されます。

## ビルド

Go 1.26.11以上を使用してください（必要なバージョンは `go.mod` を参照）。

```
go build
```

## 実行

実行例：

```
smarthome start meeting
```

`start meeting`がサブコマンド。サブコマンドを指定しない（もしくは`help`サブコマンドを指定した）場合は現在利用可能なサブコマンドの一覧が表示される。

## subcommand

サブコマンド単位で、いくつかの操作をまとめて実行することを想定しています。
利用できるサブコマンド一覧は`smarthome help`で表示されます。
`help` コマンドはコミット番号の次の行に `LLM model:` を表示します。通常は `llm.model` の有効な設定値を表示します。DSPy の場合は `/healthz` が返すモデル名を表示し、d1 を併用していれば先頭に追加します。DSPy に問い合わせできない場合はその旨と、設定されていればフォールバック先のモデル名を表示します。

組み込みのサブコマンドのほか、`macros.json` に定義したマクロもサブコマンドとして使用できます。

## 定期実行処理

Switchbotの温湿度計のデータを取得し、10分おきにInfluxDBに保存します。
`-server` はジョブの登録とスケジューラーの開始後にSlackボットを起動します。cronの初期化に失敗した場合は原因を表示して終了します。
対象となる機器は[record-temperature.go](https://github.com/johtani/smarthome/blob/master/server/cron/record-temperature.go#L11)で指定しています。

## OpenTelemetry

本ツールはOpenTelemetryに対応しています。トレース、メトリクス、ログを送信するには、以下の環境変数を設定してください。

* `OTEL_EXPORTER_OTLP_ENDPOINT` : OTLPコレクターのエンドポイント（例: `http://localhost:4318`）
* `OTEL_SERVICE_NAME` : サービス名（デフォルト: `smarthome`）
* `SMARTHOME_LOG_LEVEL` : 標準エラーとOTLPへ出力する最小ログレベル（`debug` / `info` / `warn` / `error`、デフォルト: `info`）

現在はトレース、メトリクス、ログのすべてで OTLP/HTTP エクスポーターを使用しています。シグナルごとに送信先を分ける場合は、標準の `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`、`OTEL_EXPORTER_OTLP_METRICS_ENDPOINT`、`OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` も利用できます。

ログは従来どおり標準エラーへ出力されると同時に、OTLPでも送信されます。コンテキストから抽出された `trace_id` と `span_id` が付加されるため、特定のトレースに関連するログを容易に検索できます（`slog.InfoContext` 等を使用）。

### Resolverイベントスキーマ

Resolverまわりは、OTel Event名を固定して出力します（`resolver.schema_version=v2`）。

- `resolver.decision`
- `resolver.execution`
- `resolver.feedback`

主な属性キー:

- `resolver.request_id`
- `resolver.channel`
- `resolver.input_text_hash`（平文ではなくハッシュ）
- `resolver.path`
- `llm.model`
- `resolver.prompt_version`
- `resolver.artifact_version`
- `resolver.dataset_version`
- `resolver.artifact_loaded`
- `resolver.initial_command`
- `resolver.initial_args_kind`（`empty` / `mode` / `free_text`）
- `resolver.command_corrected`
- `resolver.correction_reason`（音楽再生補正時は `specified_music_target`）
- `resolver.resolved_command`
- `resolver.resolved_args`
- `resolver.execution_status`
- `feedback.label`
- `feedback.correction`

`request_id` と `trace_id` を軸に、定期バッチで抽出・結合する想定です。

#### OTel Collector サンプルパイプライン

`config/otel-collector-resolver.sample.yaml` をベースに、トレースを通常のOTLP先に送るのに加えて、同時にファイルへも保存できます。

```yaml
exporters:
  otlphttp:
    endpoint: http://localhost:4318
  file/resolver_traces:
    path: ./tmp/otel/resolver-traces.jsonl
```

このファイル出力を、定期ジョブでCSV化して学習データ作成の前処理に使います。

#### 抽出ジョブ（PowerShell）

Collectorの `file` exporter 出力から `resolver.decision / resolver.execution / resolver.feedback` を抽出するスクリプト:

`tools/resolver-events/extract-from-collector-file.ps1`

実行例:

```powershell
pwsh tools/resolver-events/extract-from-collector-file.ps1 `
  -InputPath .\tmp\otel\resolver-traces.jsonl `
  -OutputCsv .\tmp\resolver-events\resolver-events.csv
```

Ubuntu / bash 環境では同等のシェル版も利用できます:

```bash
bash tools/resolver-events/extract-from-collector-file.sh \
  --input ./tmp/otel/resolver-traces.jsonl \
  --output ./tmp/resolver-events/resolver-events.csv
```

主に次の列を出力します:

- `resolver_schema_version`
- `resolver_request_id`
- `trace_id`
- `event_name`
- `resolver_input_text_hash`
- `resolver_path`
- `resolver_mode`
- `llm_model`
- `resolver_prompt_version`
- `resolver_artifact_version`
- `resolver_dataset_version`
- `resolver_initial_command`
- `resolver_initial_args_kind`
- `resolver_command_corrected`
- `resolver_correction_reason`
- `resolver_resolved_command`
- `resolver_resolved_args`
- `resolver_execution_status`
- `feedback_label`
- `feedback_correction`

#### Elasticsearchからレビュー候補を抽出する

`tools/resolver-events/extract-from-elasticsearch.py` は、Elasticsearchに保存された
OTel Traceを期間・index・service名で検索し、trace IDを主キーとして関連イベントを
結合します。正規化の主形式はJSONLで、CSVは閲覧用の派生出力です。
OTLPの `resourceSpans` 文書に加え、Elasticsearchのnative OTel mappingで
1 spanが1文書として保存され、Event配列が保持されない形式にも対応します。この形式では
`attributes` からresolverイベント種別を復元し、`dspy.response_body` があれば予測結果を補完します。

認証情報は引数やURLへ含めず、次の環境変数のいずれかで渡します。

- `ES_API_KEY`
- `ES_USERNAME` と `ES_PASSWORD`

実行例:

```powershell
$env:ES_API_KEY = "..."
pwsh tools/resolver-events/extract-from-elasticsearch.ps1 `
  -Url http://192.168.2.240:9200 `
  -Index ".ds-traces-generic.otel*" `
  -From 2026-08-01T00:00:00Z `
  -To 2026-08-08T00:00:00Z `
  -Service smarthome `
  -OutputDir tmp/resolver-events/2026-08-01
```

Ubuntu / bashでは同等のラッパーを利用できます。

```bash
export ES_API_KEY="..."
bash tools/resolver-events/extract-from-elasticsearch.sh \
  --url http://192.168.2.240:9200 \
  --index ".ds-traces-generic.otel*" \
  --from 2026-08-01T00:00:00Z \
  --to 2026-08-08T00:00:00Z \
  --service smarthome \
  --output-dir tmp/resolver-events/2026-08-01
```

Python 3の標準ライブラリだけを使用するため、追加パッケージのインストールは不要です。
PowerShellラッパーでPythonコマンド名を変更する場合は `-Python py` のように指定し、
bashでは `PYTHON=/path/to/python3` を設定します。Python CLIを直接実行しても同じ結果になります。

PITと `search_after` によりページングします。service名を指定した場合は
Elasticsearchの `service.name` フィールドで絞り込み、出力先には次の4ファイルを生成します。

- `review-candidates.jsonl`: 後続処理の共通入力
- `review-candidates.csv`: レビュー・閲覧用
- `audit.json`: 自動処理用の件数・欠損情報
- `audit.md`: 人が確認する監査サマリー

入力文は `dspy.request.text`、`resolver.input.preview`、
`dspy.request.utterance.preview`、LLM request body内候補の順で採用し、取得元と
`truncated` を保持します。監査にはtrace/request数、model・prompt・artifact・dataset
versionの欠損数、機密情報らしい文字列の警告件数が含まれます。出力は実データを
含むため、Git除外済みの `tmp/resolver-events/` 以下へ保存し、不要になったら削除してください。

#### レビュー候補を人手で確認する

`tools/resolver-review/review.py` は候補JSONL/CSVを1件ずつ確認するローカル専用UIです。
Python 3の標準ライブラリだけで動作し、loopbackアドレス以外では起動しません。

```powershell
python tools/resolver-review/review.py `
  --input .\tmp\resolver-events\2026-08-01\review-candidates.jsonl `
  --catalog .\tools\dspy\command_catalog.sample.json `
  --output .\tmp\resolver-events\2026-08-01\reviewed.jsonl
```

表示された `http://127.0.0.1:8765` をブラウザで開きます。採用・修正・除外・保留の
操作ごとに出力へ保存され、同じコマンドで再起動すると `case_id` を使って再開します。
`--port` でポートを変更できます。実ログだけでなく手書きfixtureや合成候補も、候補スキーマに
`case_id`、`group_id`、`source`、`input_text`、候補値を設定すれば同じ画面でレビューできます。
安全な例は `tools/resolver-review/fixtures/review-candidates.jsonl` にあります。

レビューが終わったら `tools/dspy/finalize_dataset.py` で正解を現行コマンド定義と照合し、
train/dev/test、固定回帰ケース、評価マニフェストを確定します。Qwen と LFM には同じ
`evaluation-manifest.json` を指定します。[確定と評価の手順](./tools/dspy/README.md#レビュー済みデータの確定)

出力は `resolver-reviewed/v1` JSONLです。元の候補フィールドを保持したまま、各行へ次を追加します。

- `review_status`: `unreviewed` / `accepted` / `corrected` / `excluded` / `pending`
- `reviewed`: 未レビュー以外では `true`
- `expected_command` / `expected_args`: 人が採用または修正した行だけに設定
- `reviewed_at`: レビュー操作時のUTC日時
- `review_note`: 任意の理由・メモ

UIでは未レビュー、incorrectかつ補正なし、catalog違反などを絞り込めます。同じ入力の重複と、
レビュー済み正解の矛盾も警告します。出力には実データが含まれるため、Git除外済みの `tmp/`
以下を指定し、リポジトリへコミットしないでください。

#### 合成レビュー候補を生成する

`tools/resolver-synthetic/generate.py` はcommand catalogとテンプレート設定から、レビュー前の
合成候補JSONLを再現可能に生成します。Python 3の標準ライブラリだけで動作します。

```powershell
python tools/resolver-synthetic/generate.py `
  --catalog .\tools\dspy\command_catalog.sample.json `
  --config .\tools\resolver-synthetic\templates.sample.json `
  --output .\tmp\resolver-synthetic\review-candidates.jsonl
```

設定では機器名・別名を `targets`、言い換えをscenario別の `templates` に指定します。否定や
判断不能などはvariantの `expected_command` / `expected_args` で候補正解を上書きできます。同じgroupの
展開結果は共通の `group_id` を持ち、内容から決まる `case_id` により同じ設定から同じ結果を
生成できます。各行は `source=synthetic_template`、generator、scenario、候補の
`expected_command` / `expected_args` を含みますが、`reviewed=false`、
`review_status=unreviewed` のレビュー候補です。確定datasetへ直接渡さず、上記のレビューUIで
確認してください。sampleには通常表現、口語、省略、丁寧語、表記揺れ、否定、対比、判断不能、
catalog外のprefix・enumや余分なargsを誘発するケースが含まれます。

## DSPy

オフラインで最適化と評価を行うための最小パイプラインを `tools/dspy/` に追加しています。

1. ResolverイベントCSVからデータセット生成
2. DSPyで最適化
3. オフライン評価ゲート（command/args精度しきい値）

詳細は [tools/dspy/README.md](./tools/dspy/README.md) を参照してください。 同じ Qwen で Go 直呼び・DSPy 最適化前・最適化後を比較する手順も掲載しています。

バッチ処理と外部DSPy resolverの両方で、LiteLLMは `1.106.2` 以下に制限し、
侵害報告のある `1.82.7`・`1.82.8`・`1.107.0` を明示的に除外しています（[Issue #232](https://github.com/johtani/smarthome/issues/232)）。
上限を更新する際も、これらの除外指定は維持してください。
既存の仮想環境には自動反映されないため、各ツールの `requirements.txt` を使って環境を再作成してください。
Dockerではイメージの再ビルドとコンテナの再作成が必要です。

バッチ実行例:

```powershell
pwsh tools/dspy/run-batch.ps1 -ResolverEventsCsv .\tmp\resolver-events\resolver-events.csv
```

Docker実行にも対応しています。詳細は [tools/dspy/README.md](./tools/dspy/README.md) を参照してください。

### 外部DSPy resolver（Phase E）

`resolver.mode=dspy` で使う外部HTTP resolver の最小実装は [tools/dspy-resolver/README.md](./tools/dspy-resolver/README.md) を参照してください。

コマンド判定を d1＋Qwen にする場合は、resolver 側で `D1_MODEL=d1-2B-GGUF`、`MODEL=openai/qwen3.6-35b-a3b-mtp`、`LM_API_BASE=http://<llama-swap-host>:8080/v1` を設定します。Qwen の成果物をマウントし、`DSPY_PROMPT_VERSION=resolver-v2` を指定してください。d1 が該当なしを選び、その確率が 0.50 未満のときに Qwen が全体を再判定します。引数が必要な場合も Qwen を使用します。`D1_MODEL` を空にすると従来の DSPy 単独経路に戻ります。

Docker Compose での起動例:

```powershell
docker compose -f tools/dspy-resolver/docker-compose.yml up -d --build
```

`config.json` 例:

```json
{
  "resolver": {
    "mode": "dspy",
    "dspy_endpoint": "http://localhost:18089/resolve",
    "dspy_timeout_seconds": 5
  }
}
```

## 開発ガイドライン

* **ブランチ作成**: 作業を開始する前に、必ず新しいブランチを作成してください。
* **一時ファイル**: 作業用の一時ファイルは `tmp/` ディレクトリの下に作成するか、作業が完了したら削除してください。 `tmp/` ディレクトリは `.gitignore` に含まれています。

### Goの定期脆弱性チェック

[Go Vulnerability Check](./.github/workflows/govulncheck.yml) は、毎週月曜の日本時間9:17（UTC 月曜00:17、cron: `17 0 * * 1`）に、
デフォルトブランチ（現在は `master`）の最新コミットを検査します。
`go.mod` に指定されたGoをセットアップし、`go run golang.org/x/vuln/cmd/govulncheck@latest ./...` を実行します。
既存の `Go` ワークフローによるpush・PR時の脆弱性チェックも継続します。
定期実行はワークフローをデフォルトブランチへマージした後に有効になります。
GitHub側の混雑などで実行時刻が遅延する場合があります（[scheduleの仕様](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#schedule)）。

手動実行は、リポジトリの **Actions → Go Vulnerability Check → Run workflow** から `master` を選んで実行します。
GitHub CLIからも実行できます。

```shell
gh workflow run govulncheck.yml --ref master
```

手動実行でも、検査対象は常にデフォルトブランチの最新コミットです。
実行結果はActionsの実行一覧から `govulncheck` ジョブを開き、`Vulnerability Check (govulncheck)` ステップのログで確認します。
脆弱性を検出するとコマンドの終了ステータスが非ゼロになり、ステップとジョブが失敗します。
検出内容や修正版の情報は同じログに出力されます。依存関係の更新や自動修正PR・Issueの作成は行いません。

失敗通知を受け取るには、GitHubの **Settings → Notifications → System → Actions** で **On GitHub** または **Email** を有効にします。
失敗時だけ通知する場合は **Only notify for failed workflows** を選んで保存します。
定期実行の通知先は、ワークフローファイルのcron構文を最後に変更したユーザーです。
詳細は[GitHub Actionsの通知設定](https://docs.github.com/en/subscriptions-and-notifications/how-tos/managing-github-actions-notifications)と
[定期実行の通知仕様](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#schedule)を参照してください。

## ライセンス

MITライセンス
