import { computed } from 'vue'
import {
  defineWebApplication,
  useAuthStore,
  useResourcesStore,
  useSpacesStore,
  type ActionExtension,
  type AppMenuItemExtension,
  type CustomComponentExtension,
  type Extension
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
      // Mounts ImportModal + SSE listener globally without rendering any visible header UI.
      const modalHostExt: CustomComponentExtension = {
        id: 'url-importer-modal-host',
        type: 'customComponent',
        extensionPointIds: ['app.runtime.header.right'],
        content: GlobalProgress
      }

      const uploadMenuActionExt: ActionExtension = {
        id: 'url-importer-upload-menu-action',
        type: 'action',
        extensionPointIds: ['app.files.upload-menu'],
        action: {
          name: 'url-importer-from-url',
          icon: 'link',
          label: () => 'URL からインポート',
          isVisible: () => Boolean(useAuthStore().accessToken),
          handler: (options?: Record<string, unknown>) => {
            const resourcesStore = useResourcesStore()
            const spacesStore = useSpacesStore()
            const { openImportModal } = useUrlImporter()

            const optSpace = options?.space as { id?: string; name?: string } | undefined
            const optFolder = options?.currentFolder as { path?: string } | undefined

            const currentFolder = resourcesStore.currentFolder
            const spaceId =
              optSpace?.id || spacesStore.currentSpace?.id || spacesStore.personalSpace?.id || ''
            const targetPath = optFolder?.path || currentFolder?.path || '/'
            const spaceName =
              optSpace?.name ||
              spacesStore.currentSpace?.name ||
              spacesStore.spaces.find((s) => s.id === spaceId)?.name

            openImportModal({
              spaceId,
              targetPath,
              spaceName
            })
          }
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

      return [modalHostExt, uploadMenuActionExt, appMenuExt]
    })

    return {
      appInfo,
      routes,
      extensions
    }
  }
})
