<script setup lang="ts">
import { computed, onActivated, onMounted, onUnmounted, ref, watch } from 'vue'
import { api } from '@/api'
import { notify, reportError } from '@/store/toast'
import type { ThumbRecord, ThumbStats } from '@/types'

const keyword = ref('')
const records = ref<ThumbRecord[]>([])
const stats = ref<ThumbStats>({ total: 0, totalBytes: 0, databasePath: '' })
const loading = ref(false)
const exporting = ref(false)
const importing = ref(false)
const deletingId = ref<string | null>(null)

// 内置预览（不走外部浏览器）
const preview = ref<string | null>(null)
const previewLoading = ref(false)

let debounce: number | undefined

const statCards = computed(() => [
  { label: '缩略图总数', value: stats.value.total, tone: 'tone-sky', foot: 'thumbs.db 持久化记录' },
  { label: '占用空间', value: formatBytes(stats.value.totalBytes), tone: 'tone-gold', foot: 'JPEG 有损压缩字节' },
  { label: '存储位置', value: '本地', tone: 'tone-green', foot: stats.value.databasePath || '—' },
])

function formatBytes(n: number): string {
  if (!n) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let v = n
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(v >= 10 || i === 0 ? 0 : 1)} ${units[i]}`
}

/** 页面被 KeepAlive 缓存：每次重新进入时 onMounted 不会触发，需 onActivated 刷新。 */
onMounted(() => void load())
onActivated(() => void load())
onUnmounted(() => {
  if (debounce !== undefined) window.clearTimeout(debounce)
})
watch(keyword, () => {
  if (debounce !== undefined) window.clearTimeout(debounce)
  debounce = window.setTimeout(load, 300)
})

async function load() {
  loading.value = true
  try {
    const [list, s] = await Promise.all([api.listThumbnails(keyword.value, true), api.getThumbStats()])
    records.value = list
    stats.value = s
  } catch (e) {
    reportError(e, '读取缩略图库失败')
  } finally {
    loading.value = false
  }
}

function dataUrlOf(rec: ThumbRecord): string {
  if (!rec.data) return ''
  return `data:${rec.mime || 'image/jpeg'};base64,${rec.data}`
}

/** 由图片名称（如 p2638827823）拼接豆瓣 CDN 完整原图 URL。 */
function fullURL(rec: ThumbRecord): string {
  const id = rec.id.trim()
  if (!id) return ''
  return `https://img1.doubanio.com/view/photo/m/public/${id}.jpg`
}

/** 点击缩略图：优先经后端代理加载拼接的完整原图（带 Referer，避开防盗链），失败回退缩略图。 */
async function openPreview(rec: ThumbRecord) {
  if (previewLoading.value) return
  const full = fullURL(rec)
  previewLoading.value = true
  try {
    if (full) {
      preview.value = await api.previewPoster(full)
    } else if (rec.data) {
      preview.value = dataUrlOf(rec)
    }
  } catch {
    // 原图加载失败（网络/CDN）时回退到已存储的缩略图。
    if (rec.data) preview.value = dataUrlOf(rec)
    else reportError('加载原图失败', '原图加载失败')
  } finally {
    previewLoading.value = false
  }
}

function closePreview() {
  preview.value = null
}

async function removeThumb(rec: ThumbRecord) {
  deletingId.value = rec.id
  try {
    const deleted = await api.deleteThumbnail(rec.id)
    if (deleted) {
      notify(`已删除缩略图「${rec.id}」`, 'success')
      await load()
    }
  } catch (e) {
    reportError(e, '删除缩略图失败')
  } finally {
    deletingId.value = null
  }
}

async function exportThumbs() {
  exporting.value = true
  try {
    const path = await api.thumbExport()
    if (path) notify(`已导出到 ${path}`, 'success')
  } catch (e) {
    reportError(e, '导出失败')
  } finally {
    exporting.value = false
  }
}

async function importThumbs() {
  importing.value = true
  try {
    const result = await api.thumbImport()
    if (result.total === 0) {
      notify('导入文件中没有记录', 'info')
      return
    }
    notify(`导入完成：共 ${result.total} 条，导入 ${result.imported} 条，去重跳过 ${result.skipped} 条`, 'success', 5000)
    await load()
  } catch (e) {
    reportError(e, '导入失败')
  } finally {
    importing.value = false
  }
}

function formatTime(value: string) {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <div class="page-body fade-in-up">
    <div class="page-head">
      <div>
        <h1 class="page-title">缩略图库</h1>
        <p class="page-subtitle">管理按图片名称存储的缩略图：查看、删除与批量导入导出</p>
      </div>
      <div class="head-actions">
        <button class="btn btn-ghost btn-sm" type="button" :disabled="importing || exporting" @click="exportThumbs">
          <span v-if="exporting" class="spinner" />{{ exporting ? '导出中…' : '导出' }}
        </button>
        <button class="btn btn-ghost btn-sm" type="button" :disabled="importing || exporting" @click="importThumbs">
          <span v-if="importing" class="spinner" />{{ importing ? '导入中…' : '导入' }}
        </button>
        <button class="btn btn-ghost btn-sm" type="button" :disabled="loading" @click="load">
          <span v-if="loading" class="spinner" />刷新
        </button>
      </div>
    </div>

    <section class="glass-card card-pad">
      <div class="search-row">
        <div class="field grow">
          <span class="field-label">关键字</span>
          <input v-model="keyword" class="input" placeholder="按图片名称（如 p2638827823）或来源 URL 检索…" spellcheck="false" />
        </div>
      </div>
    </section>

    <div class="metric-grid three">
      <div v-for="(c, i) in statCards" :key="c.label" class="glass-card metric-card is-hoverable"
        :class="c.tone" :style="{ animationDelay: `${i * 60}ms` }">
        <div class="metric-label">{{ c.label }}</div>
        <div class="metric-value mono">{{ c.value }}</div>
        <div class="metric-foot">{{ c.foot }}</div>
      </div>
    </div>

    <section class="glass-card card-pad">
      <div class="row-between" style="margin-bottom: 14px">
        <h2 class="section-title">缩略图列表</h2>
        <span class="dim" style="font-size: 12px">{{ records.length }} 条</span>
      </div>
      <div v-if="loading" class="empty-state"><span class="spinner" /> 加载中…</div>
      <div v-else-if="!records.length" class="empty-state">
        <div class="empty-icon">◈</div>
        <div>{{ keyword ? '没有匹配的缩略图' : '暂无缩略图，在「历史记录」详情中查看海报时会自动生成' }}</div>
      </div>
      <div v-else class="thumb-grid">
        <div v-for="rec in records" :key="rec.id" class="thumb-card">
          <button type="button" class="thumb-tile" :title="rec.id" @click="openPreview(rec)">
            <img v-if="rec.data" :src="dataUrlOf(rec)" :alt="rec.id" loading="lazy" />
            <span v-else class="thumb-fallback">◈</span>
          </button>
          <div class="thumb-meta">
            <div class="mono thumb-id" :title="rec.id">{{ rec.id }}</div>
            <div class="cell-dim thumb-dims">{{ rec.width }}×{{ rec.height }} · {{ formatBytes(rec.fileSize) }}</div>
            <div class="cell-dim thumb-time">{{ formatTime(rec.createdAt) }}</div>
          </div>
          <button
            class="link-btn link-danger thumb-delete"
            type="button"
            :disabled="deletingId === rec.id"
            @click="removeThumb(rec)"
          >
            {{ deletingId === rec.id ? '删除中…' : '删除' }}
          </button>
        </div>
      </div>
    </section>

    <teleport to="body">
      <div v-if="preview" class="poster-mask" @click.self="closePreview">
        <div class="poster-modal">
          <div class="glass-card poster-frame">
            <img :src="preview" alt="缩略图预览" class="poster-image" />
          </div>
          <button class="btn btn-ghost poster-close" type="button" @click="closePreview">关闭预览</button>
        </div>
      </div>
    </teleport>
  </div>
</template>

<style scoped>
.search-row {
  display: flex;
  align-items: flex-end;
  gap: 16px;
}
.head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.metric-grid.three {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}
.metric-card {
  animation: fadeInUp 0.45s var(--ease) both;
}
.thumb-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: 14px;
  max-height: 560px;
  overflow-y: auto;
  padding-right: 4px;
}
.thumb-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px;
  border-radius: 12px;
  border: 1px solid var(--line);
  background: rgba(11, 15, 26, 0.5);
  transition: border-color 0.2s var(--ease), transform 0.2s var(--ease);
}
.thumb-card:hover {
  border-color: rgba(245, 184, 65, 0.4);
  transform: translateY(-2px);
}
.thumb-tile {
  display: block;
  padding: 0;
  aspect-ratio: 2 / 3;
  border-radius: 8px;
  overflow: hidden;
  border: 1px solid var(--line);
  background: rgba(6, 10, 18, 0.6);
  cursor: pointer;
}
.thumb-tile img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}
.thumb-fallback {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 100%;
  font-size: 26px;
  color: var(--text-3);
}
.thumb-meta {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}
.thumb-id {
  font-size: 11.5px;
  color: var(--text-1);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.thumb-dims,
.thumb-time {
  font-size: 10.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.thumb-delete {
  align-self: flex-start;
  font-size: 11px;
}
.link-btn {
  border: none;
  background: transparent;
  color: var(--sky);
  font-size: 12px;
  font-family: inherit;
  cursor: pointer;
  padding: 0;
}
.link-btn:hover {
  color: var(--gold-1);
  text-decoration: underline;
}
.link-btn.link-danger {
  color: #f87171;
}
.link-btn.link-danger:hover {
  color: #fca5a5;
}
.poster-mask {
  position: fixed;
  inset: 0;
  z-index: 140;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(5, 8, 15, 0.6);
  backdrop-filter: blur(6px);
}
.poster-modal {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 14px;
  max-width: calc(100vw - 48px);
  max-height: calc(100vh - 80px);
}
.poster-frame {
  padding: 10px;
  max-width: calc(100vw - 48px);
  max-height: calc(100vh - 140px);
  display: flex;
  align-items: center;
  justify-content: center;
}
.poster-image {
  max-width: 100%;
  max-height: calc(100vh - 180px);
  border-radius: 8px;
  display: block;
  user-select: text;
}
.poster-close {
  min-width: 120px;
}
</style>