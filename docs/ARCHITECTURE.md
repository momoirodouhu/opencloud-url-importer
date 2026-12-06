# アーキテクチャ & 接続仕様書

## 1. ネットワーク・プロキシ構成

CORS 回避と認証トークン受け渡しのため、OpenCloud と同一オリジン配下にパスを切る。

```text
ブラウザ (OpenCloud Web + Extension)
  │
  ▼ https://cloud.example.com
リバースプロキシ (Traefik / Nginx / Caddy 等)
  ├─ /*                     ──▶ OpenCloud (opencloud:9200)
  ├─ /apps/url-importer/*   ──▶ Web Extension 静的アセット
  └─ /api/url-importer/*    ──▶ 中継バックエンド (importer:8080) ※SSEバッファリング無効
                                  │
                                  ▼ 内部通信 (http://opencloud:9200)
                                OpenCloud
```

---

## 2. OpenCloud 連携 API フロー

### 2.1 ユーザー検証・識別
フロントから受け取った `Authorization: Bearer <oidc_token>` を OpenCloud へ転送して検証する。
* `GET /graph/v1.0/me`
  * 成功（`200`）でユーザー有効性を確認し、Basic 認証に必要なユーザー識別子（`username` / `id`）を取得する。

### 2.2 App Token 管理（`auth-app`）
* **発行**: `POST /auth-app/tokens?expiry=24h`（`Authorization: Bearer <oidc_token>`）
  * レスポンスから平文トークン（作成時のみ返却）およびトークン識別子を取得・保持する。
* **一覧**: `GET /auth-app/tokens`
  * トークン識別子（UUID / ハッシュ ID）の確認に使用。
* **削除**: `DELETE /auth-app/tokens`
  * トークン識別子を指定して削除する。
* **注意事項**: `auth-app` は期限切れトークンを自動削除しないため（OpenCloud Issue #3951）、使用後は必ず `DELETE` する。また、App Token 自体にリフレッシュ機能はない。

### 2.3 TUS 再開可能アップロード
ここからは **`Authorization: Basic <base64(username:appToken)>`** を使用する。

1. **TUS 機能確認（起動時または初回）**:
   * `GET /ocs/v1.php/cloud/capabilities?format=json` の `tus_support` を確認し、`creation-defer-length` 等の対応状況を把握する。
2. **セッション作成 (`POST`)**:
   * エンドポイント: `POST /dav/spaces/<spaceId>/<folderPath>`（または `/remote.php/dav/spaces/<spaceId>/<folderPath>`）
   * ヘッダ:
     * `Tus-Resumable: 1.0.0`
     * `Upload-Length: <bytes>`（不明時は `Upload-Defer-Length: 1`）
     * `Upload-Metadata: filename <base64(filename)>`
   * レスポンス: `201 Created` ＋ `Location` ヘッダ（例: `/data/tus/<transfer-token>`）
3. **チャンク送信 (`PATCH`)**:
   * ヘッダ: `Tus-Resumable: 1.0.0`, `Upload-Offset: <offset>`, `Content-Type: application/offset+octet-stream`
4. **再開確認 (`HEAD`)**:
   * 返却された `Upload-Offset` ヘッダを読み取り、続きのバイト位置を特定する。

> **実装上の注意（`Location` ヘッダの書き換え）**:
> OpenCloud が返す `Location` ヘッダが外部 URL（`https://cloud.example.com/data/tus/...`）のフル URL になる場合がある。バックエンドが内部 URL（`http://opencloud:9200`）で通信する場合は、`Location` からパス部分（`/data/tus/...`）のみを抽出して内部ベース URL と結合すること。

---

## 3. 中継バックエンド API 設計（案）

すべてのエンドポイントは `Authorization: Bearer <oidc_token>` を必須とする（SSE の `EventSource` を使う場合は短命ワンタイムチケットや `fetch` ストリームを使用）。

| メソッド | パス | 説明 |
|---|---|---|
| `POST` | `/api/url-importer/jobs` | ジョブ投入 `{ url, spaceId, targetPath, filename? }` |
| `GET` | `/api/url-importer/jobs` | ログイン中ユーザーのジョブ一覧取得 |
| `GET` | `/api/url-importer/events` | SSE 進捗ストリーム（`job_updated` 等を配信） |
| `POST` | `/api/url-importer/jobs/:id/resume` | 期限切れ停止・失敗ジョブの手動リフレッシュ再開 |
| `DELETE` | `/api/url-importer/jobs/:id` | ジョブのキャンセル（進行中）または履歴削除 |
