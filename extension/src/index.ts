import { computed } from 'vue'
import {
  defineWebApplication,
  useAuthStore,
  useResourcesStore,
  useSpacesStore,
  type AppMenuItemExtension,
  type CustomComponentExtension,
  type Extension,
  type FloatingActionButtonExtension
} from '@opencloud-eu/web-pkg'
import GlobalProgress from './components/GlobalProgress.vue'
import JobsView from './components/JobsView.vue'
import { useUrlImporter } from './composables/useUrlImporter'

export default defineWebApplication({
  setup() {
    const appInfo = {
      id: 'url-importer',
      name: 'URL Importer',
      icon: 'link',
      color: '#2563eb'
    }

    const routes = [
      {
        name: 'url-importer-jobs',
        path: '/',
        component: JobsView,
        meta: {
          authContext: 'user',
          title: 'URL Importer'
        }
      }
    ]

    const extensions = computed<Extension[]>(() => {
      const globalProgressExt: CustomComponentExtension = {
        id: 'url-importer-global-progress',
        type: 'customComponent',
        extensionPointIds: ['app.runtime.global-progress-bar'],
        content: GlobalProgress
      }

      const fabExt: FloatingActionButtonExtension = {
        id: 'url-importer-fab',
        type: 'floatingActionButton',
        label: () => 'URL からインポート',
        tooltip: () => '外部 URL から現在のフォルダへファイルを保存',
        icon: 'link',
        mode: () => 'handler',
        isVisible: () => {
          const authStore = useAuthStore()
          return Boolean(authStore.accessToken)
        },
        handler: () => {
          const resourcesStore = useResourcesStore()
          const spacesStore = useSpacesStore()
          const { openImportModal } = useUrlImporter()

          const currentFolder = resourcesStore.currentFolder
          const spaceId = spacesStore.currentSpace?.id || spacesStore.personalSpace?.id || ''
          const targetPath = currentFolder?.path || '/'
          const spaceName =
            spacesStore.currentSpace?.name || spacesStore.spaces.find((s) => s.id === spaceId)?.name

          openImportModal({
            spaceId,
            targetPath,
            spaceName
          })
        }
      }

      const appMenuExt: AppMenuItemExtension = {
        id: 'url-importer-menu-item',
        type: 'appMenuItem',
        label: () => 'URL Importer',
        icon: 'link',
        color: '#2563eb',
        path: '/url-importer'
      }

      return [globalProgressExt, fabExt, appMenuExt]
    })

    return {
      appInfo,
      routes,
      extensions
    }
  }
})
