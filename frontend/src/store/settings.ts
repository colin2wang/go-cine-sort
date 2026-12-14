import { ref } from 'vue'

/** 设置页是否有未保存的修改，由 SettingsView 维护。 */
export const settingsDirty = ref(false)

/** 保存是否进行中。 */
export const settingsSaving = ref(false)

/** 是否正处于设置页，由 App.vue 根据路由维护。 */
export const settingsActive = ref(false)

/** 由 SettingsView 注册的保存入口，供全局悬浮保存按钮调用。 */
export const settingsSave = ref<(() => Promise<void>) | null>(null)