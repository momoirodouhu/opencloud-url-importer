# OpenCloud URL Importer

OpenCloud Web UI 上から外部 URL を指定し、サーバー間ストリーミング転送（TUS 再開可能アップロード対応）でファイルを保存するための拡張 App プロジェクトです。

## ディレクトリ構成

```text
opencloud-url-importer/
├── README.md                       # 本ドキュメント
├── docs/
│   ├── REQUIREMENTS.md             # 要件定義書
│   ├── ARCHITECTURE.md             # システム構成・OpenCloud連携API仕様
│   └── HANDOFF.md                  # 開発引き継ぎ・実装フェーズ
├── backend/                        # 中継バックエンド (Go / Node.js 等)
│   └── README.md
├── extension/                      # OpenCloud Web Extension (Vue.js + TS)
│   └── README.md
└── deploy/                         # リバースプロキシ・コンテナ連携例
    ├── docker-compose.example.yml
    └── nginx.example.conf
```

## まず読むべきドキュメント
1. [要件定義書](docs/REQUIREMENTS.md) — 機能・認証・セキュリティ要件の全体像
2. [アーキテクチャ & 接続仕様書](docs/ARCHITECTURE.md) — OpenCloud（`auth-app` / `TUS` / `/graph/v1.0/me`）との連携方法
3. [開発引き継ぎドキュメント](docs/HANDOFF.md) — 決定事項と Phase 1〜4 の実装順
