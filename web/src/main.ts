import { createApp } from 'vue'
import { createPinia } from 'pinia'
import { createRouter, createWebHashHistory } from 'vue-router'
import App from './App.vue'
import './styles/theme.css'

const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/', redirect: '/instances' },
    { path: '/instances', name: 'instances', component: () => import('./views/EmptyView.vue') },
    {
      path: '/instances/:id',
      name: 'instance',
      component: () => import('./views/InstanceDetailView.vue'),
    },
    { path: '/settings', name: 'settings', component: () => import('./views/SettingsView.vue') },
    { path: '/groups', redirect: '/instances' },
    { path: '/binary', redirect: '/settings' },
  ],
})

const app = createApp(App)
app.use(createPinia())
app.use(router)
app.mount('#app')
