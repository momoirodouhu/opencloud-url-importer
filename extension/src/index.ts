import { computed } from 'vue'
import {
  defineWebApplication,
  type AppMenuItemExtension,
  type CustomComponentExtension,
  type Extension
} from '@opencloud-eu/web-pkg'
import GlobalProgress from './components/GlobalProgress.vue'
import JobsView from './components/JobsView.vue'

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
      const headerProgressExt: CustomComponentExtension = {
        id: 'url-importer-header-widget',
        type: 'customComponent',
        extensionPointIds: ['app.runtime.header.right'],
        content: GlobalProgress
      }

      const appMenuExt: AppMenuItemExtension = {
        id: 'url-importer-menu-item',
        type: 'appMenuItem',
        label: () => 'URL Importer',
        icon: 'link',
        color: '#2563eb',
        path: '/url-importer'
      }

      return [headerProgressExt, appMenuExt]
    })

    return {
      appInfo,
      routes,
      extensions
    }
  }
})
