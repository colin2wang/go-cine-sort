<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import AppSidebar from '@/components/AppSidebar.vue'
import AppHeader from '@/components/AppHeader.vue'
import AppLogPanel from '@/components/AppLogPanel.vue'
import AppStatusBar from '@/components/AppStatusBar.vue'
import AppToast from '@/components/AppToast.vue'
import { installTaskEvents } from '@/store/task'
import { settingsActive, settingsSave, settingsSaving, settingsDirty } from '@/store/settings'
import { api } from '@/api'

const collapsed = ref(false)
const route = useRoute()

watch(
  () => route.name,
  (name) => {
    settingsActive.value = name === 'settings'
    if (name !== 'settings') {
      settingsDirty.value = false
      settingsSaving.value = false
      settingsSave.value = null
    }
  },
  { immediate: true },
)

onMounted(() => {
  installTaskEvents()
  void api.ping().catch(() => {})
})
</script>

<template>
  <div class="app-shell" :class="{ 'is-collapsed': collapsed }">
    <div class="app-sidebar">
      <AppSidebar :collapsed="collapsed" @toggle="collapsed = !collapsed" />
    </div>
    <div class="app-header">
      <AppHeader />
    </div>
    <div class="main-wrap">
      <main class="app-main">
        <RouterView v-slot="{ Component }">
          <Transition name="route-fade" mode="out-in">
            <KeepAlive>
              <component :is="Component" />
            </KeepAlive>
          </Transition>
        </RouterView>
      </main>

      <Transition name="fab-fade">
        <button
          v-if="settingsActive"
          class="save-fab"
          :class="{ 'is-dim': !settingsDirty || settingsSaving }"
          :disabled="!settingsDirty || settingsSaving"
          type="button"
          @click="settingsSave?.()"
        >
          <span v-if="settingsSaving" class="spinner" />{{ settingsSaving ? '保存中…' : '保存' }}
        </button>
      </Transition>
    </div>
    <div class="app-logs">
      <AppLogPanel />
    </div>
    <div class="app-status">
      <AppStatusBar />
    </div>
    <AppToast />
  </div>
</template>

<style scoped>
.main-wrap {
  grid-area: main;
  position: relative;
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
}
.main-wrap .app-main {
  flex: 1;
  min-height: 0;
}
.save-fab {
  position: absolute;
  right: 24px;
  bottom: 24px;
  z-index: 100;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-width: 92px;
  height: 42px;
  padding: 0 20px;
  border-radius: 12px;
  border: 1px solid transparent;
  font-size: 13px;
  font-weight: 600;
  font-family: inherit;
  color: #241a05;
  cursor: pointer;
  white-space: nowrap;
  background: linear-gradient(120deg, var(--gold-1), var(--gold-2));
  box-shadow: 0 10px 26px rgba(232, 163, 23, 0.32);
  transition: transform 0.2s var(--ease), box-shadow 0.2s var(--ease), opacity 0.2s;
}
.save-fab:hover:not(:disabled) {
  transform: translateY(-2px);
  box-shadow: 0 14px 32px rgba(232, 163, 23, 0.44);
  background: linear-gradient(120deg, #ffc75c, #eea91a);
}
.save-fab:active:not(:disabled) {
  transform: translateY(0) scale(0.97);
}
.save-fab:disabled {
  cursor: not-allowed;
}
.save-fab.is-dim {
  opacity: 0.45;
  box-shadow: 0 6px 16px rgba(232, 163, 23, 0.16);
}
.fab-fade-enter-active,
.fab-fade-leave-active {
  transition: opacity 0.2s var(--ease), transform 0.2s var(--ease);
}
.fab-fade-enter-from,
.fab-fade-leave-to {
  opacity: 0;
  transform: translateY(8px);
}
</style>
