# Extension (OpenCloud Web Extension)

OpenCloud Web（Vue.js + TypeScript）に組み込むフロントエンド拡張用のディレクトリ。

## 技術スタック・参考パッケージ
* `@opencloud-eu/web-pkg`
* `@opencloud-eu/web-client`
* `@opencloud-eu/design-system`
* 参考リポジトリ: https://github.com/opencloud-eu/web-extensions

## 想定ディレクトリ構成
```text
extension/
├── src/
│   ├── index.ts                # defineWebApplication による拡張・ルート登録
│   ├── composables/
│   │   └── useUrlImporter.ts   # /api/url-importer/* 通信・SSE購読・認証トークン付与
│   └── components/
│       ├── ImportModal.vue     # URL・ファイル名入力モーダル
│       ├── GlobalProgress.vue  # app.runtime.global-progress-bar 用ウィジェット
│       └── JobsView.vue        # 専用 App 画面（ジョブ一覧・再開・キャンセル）
├── package.json
└── vite.config.ts
```

## 登録予定の Extension Points
1. **`ActionExtension` / `FloatingActionButtonExtension`**: 現在のフォルダ（`spaceId`, `path`）を引き継いで `ImportModal.vue` を開く。
2. **`CustomComponentExtension`** (`extensionPointIds: ['app.runtime.global-progress-bar']`): 画面遷移しても消えない進捗バーを表示。
3. **`AppMenuItemExtension`**: ジョブ一覧・履歴管理画面へのリンクをアプリスイッチャーに追加。
