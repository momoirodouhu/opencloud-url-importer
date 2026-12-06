# デプロイ & 組み込み手順

## 1. コンポーネント構成
1. **`url-importer-backend`** (`../backend/Dockerfile`): 中継バックエンド（ポート `8080`、`/data` に SQLite DB とスプール用一時ファイルを保存）
2. **`url-importer-extension`** (`../extension/Dockerfile`): ビルド済み Web Extension 静的アセット（`index.js`, `opencloud-url-importer-extension.css`）
3. **リバースプロキシ**: OpenCloud と同一オリジン配下に以下をルーティング（[nginx.example.conf](nginx.example.conf) 参照）
   - `/api/url-importer/` → `url-importer-backend:8080`（**SSE 用に `proxy_buffering off;` 必須**）
   - `/apps/url-importer/` → `url-importer-extension:80`
   - `/` → OpenCloud (`opencloud:9200`)

## 2. OpenCloud `web.config.json` への登録
OpenCloud の `web.config.json`（`WEB_UI_CONFIG` 等）に [web.config.example.json](web.config.example.json) の `external_apps` エントリを追加します。

```json
{
  "external_apps": [
    {
      "id": "url-importer",
      "path": "/apps/url-importer/js/remoteEntry.mjs"
    }
  ]
}
```

## 3. 動作確認チェックリスト
1. **ヘルスチェック**:
   `curl -sS https://<your-opencloud-host>/api/url-importer/healthz`
   → `status: "ok"` と `tusSupport` が返ること。
2. **UI 反映**:
   - アプリスイッチャーに「URL Importer」が表示されること。
   - フォルダ内のフローティングアクションボタンに「URL からインポート」が表示されること。
3. **転送・再開テスト**:
   - 既知サイズ URL（`Content-Length` あり）のストリーミング転送
   - サイズ不明 URL（`Content-Length` なし）の `spooling` → `uploading` 2段階表示
   - 進行中キャンセル / バックエンド再起動後の `paused_expired` →「再開」ボタンでの復旧
