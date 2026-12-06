# 開発引き継ぎドキュメント（Handoff）

## 1. 決定済みの設計方針
* **方式**: OpenCloud Web Extension + 軽量中継バックエンド（案A）。
  * ブラウザ単体では外部 URL 取得時に CORS でブロックされるため、中継バックエンドを採用。
* **進捗表示**:
  * バックエンドから **SSE** で進捗を配信。
  * OpenCloud 本体のアップロードバー（Uppy ベース）には混ぜず、Web Extension の **`CustomComponentExtension`**（`app.runtime.global-progress-bar` 等）と専用 App 画面で進捗・履歴を表示。
* **認証・長時間転送対策**:
  * ユーザーの OIDC Access Token で **`POST /auth-app/tokens?expiry=24h`** を自動発行し、Basic 認証で TUS アップロードを実行。
  * 同一ユーザーの進行中ジョブ間では App Token を共有（参照カウント管理）し、0 件になったら `DELETE /auth-app/tokens` で破棄。
  * OpenCloud 側の未完了 TUS 保持期限（`STORAGE_USERS_UPLOAD_EXPIRATION`）のデフォルトが **24 時間** のため、24 時間超の中断は UI の「再開」ボタンから最新 OIDC トークンで App Token を再発行して復旧する。

---

## 2. 未決事項・最初に決めるべきこと
1. **バックエンドの実装言語**:
   * **Go**（推奨: `tus` クライアント実装やストリーミング・SSRF 対策の `net.Dialer` 制御が書きやすく、単一バイナリで軽量コンテナになる）または **Node.js / TypeScript**（フロントと型共有しやすい）。
2. **OpenCloud 側の検証環境**:
   * ローカルの Docker Compose で `opencloud`（および `web.config.json` の `external_apps` 設定）を起動できる状態を用意する。
3. **`Upload-Defer-Length` の実機確認**:
   * 対象 OpenCloud バージョンの `/ocs/v1.php/cloud/capabilities?format=json` で `tus_support` の `creation-defer-length` が有効か確認する（非対応の場合、`Content-Length` 不明 URL は一時バッファリング等が必要になる）。

---

## 3. 推奨実装フェーズ

### Phase 1: バックエンド疎通プロトタイプ
* `/graph/v1.0/me` による Bearer 検証
* `/auth-app/tokens` の発行・削除
* 固定 URL → SSRF チェック → OpenCloud TUS（`POST` / `PATCH` / `HEAD`）へのストリーミング転送

### Phase 2: ジョブキュー・永続化・SSE
* SQLite スキーマ（`jobs` テーブル）作成
* 同時実行数制限付きワーカーキュー（3〜5 並列）
* ユーザー単位の App Token 参照カウント管理
* `GET /api/url-importer/events`（SSE）実装と再起動時の自動再開処理

### Phase 3: OpenCloud Web Extension
* `@opencloud-eu/web-pkg` ベースのプロジェクト初期化（`opencloud-eu/web-extensions` を参考）
* URL 投入モーダル（`ActionExtension` / `FloatingActionButtonExtension` 等）
* グローバル進捗ウィジェット（`CustomComponentExtension`）
* 専用 App 画面（ジョブ一覧・キャンセル・期限切れ時の「再開」ボタン）

### Phase 4: 結合・リバースプロキシ設定
* `deploy/docker-compose.example.yml` / `nginx.example.conf` をベースに実環境へ組み込み
* 巨大ファイル転送・強制再起動・トークン期限切れからの再開テスト

---

## 4. 参考リンク
* OpenCloud Web Extensions: https://github.com/opencloud-eu/web-extensions
* OpenCloud Web: https://github.com/opencloud-eu/web
* OpenCloud Docs: https://docs.opencloud.eu/
