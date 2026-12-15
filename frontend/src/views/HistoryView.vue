<script setup lang="ts">
import { computed, onActivated, onMounted, onUnmounted, ref, watch } from 'vue'
import { api } from '@/api'
import { notify, reportError } from '@/store/toast'
import type { HistoryStats, MovieDetail, MovieRecord, PosterRecord, ThumbRecord } from '@/types'

const keyword = ref('')
const sortBy = ref<'newest' | 'rating'>('newest')
const records = ref<MovieRecord[]>([])
const stats = ref<HistoryStats>({ total: 0, averageRating: 0, posterTotal: 0 })
const loading = ref(false)
const exporting = ref(false)
const importing = ref(false)
const drawerOpen = ref(false)
const detail = ref<MovieDetail | null>(null)
const detailLoading = ref(false)

// 编辑（来自原数据库管理页）
const draft = ref<MovieDetail | null>(null)
const editing = ref(false)
const saving = ref(false)
const deletingSid = ref<string | null>(null)
/** 用名称列表编辑的字段：前端以逗号/换行分隔，后端按行重建子表。 */
const listDrafts = ref<{ directors: string; actors: string; genres: string; releaseDates: string }>({
  directors: '',
  actors: '',
  genres: '',
  releaseDates: '',
})

// 海报内置预览（不走外部浏览器）
const posterPreview = ref<string | null>(null)
const posterLoading = ref(false)
/** 缩略图数据库缓存：图片名称（如 p2638827823）-> data URL；懒生成，失败标记回退。 */
const thumbCache = ref<Record<string, string>>({})
const thumbFailed = ref<Set<string>>(new Set())

let debounce: number | undefined

const sorted = computed(() => {
  const list = [...records.value]
  if (sortBy.value === 'rating') {
    return list.sort((a, b) => parseFloat(b.rating || '0') - parseFloat(a.rating || '0'))
  }
  return list
})
const statCards = computed(() => [
  { label: '已整理影片', value: stats.value.total, tone: 'tone-sky', foot: 'SQLite 持久化记录' },
  { label: '平均评分', value: stats.value.averageRating.toFixed(1), tone: 'tone-gold', foot: '豆瓣评分均值' },
  { label: '归档海报', value: stats.value.posterTotal, tone: 'tone-green', foot: '已下载海报记录' },
])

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
    const [list, s] = await Promise.all([api.listHistory(keyword.value), api.getHistoryStats()])
    records.value = list
    stats.value = s
  } catch (e) {
    reportError(e, '读取历史记录失败')
  } finally {
    loading.value = false
  }
}

async function exportDatabase() {
  exporting.value = true
  try {
    const path = await api.databaseExport()
    if (path) notify(`已导出到 ${path}`, 'success')
  } catch (e) {
    reportError(e, '导出失败')
  } finally {
    exporting.value = false
  }
}

async function importDatabase() {
  importing.value = true
  try {
    const result = await api.databaseImport()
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

async function openDetail(sid: string) {
  drawerOpen.value = true
  detailLoading.value = true
  detail.value = null
  editing.value = false
  draft.value = null
  try {
    detail.value = await api.getHistoryDetail(sid)
    if (detail.value?.posters?.length) void loadThumbs(detail.value.posters)
    for (const p of detail.value?.posters ?? []) void probeThumbMeta(p.originalUrl)
    if (detail.value?.posterUrl) void probeThumbMeta(detail.value.posterUrl)
    void loadHeaderThumb()
  } catch (e) {
    reportError(e, '读取详情失败')
  } finally {
    detailLoading.value = false
  }
}

function parseList(text: string): string[] {
  return text
    .split(/[\n,，]/)
    .map((s) => s.trim())
    .filter(Boolean)
}

function joinList(items: string[] | undefined): string {
  return (items ?? []).join('，')
}

function startEdit() {
  if (!detail.value) return
  draft.value = { ...detail.value }
  listDrafts.value = {
    directors: joinList(detail.value.directors),
    actors: joinList(detail.value.actors),
    genres: joinList(detail.value.genres),
    releaseDates: joinList(detail.value.releaseDates),
  }
  editing.value = true
}

async function saveEdit() {
  if (!draft.value) return
  saving.value = true
  try {
    const saved = await api.databaseUpdate({
      ...draft.value,
      directors: parseList(listDrafts.value.directors),
      actors: parseList(listDrafts.value.actors),
      genres: parseList(listDrafts.value.genres),
      releaseDates: parseList(listDrafts.value.releaseDates),
    })
    detail.value = saved
    editing.value = false
    draft.value = null
    notify('记录已更新', 'success')
    await load()
  } catch (e) {
    reportError(e, '更新记录失败')
  } finally {
    saving.value = false
  }
}

async function removeRecord(record: MovieRecord) {
  deletingSid.value = record.sid
  try {
    const deleted = await api.databaseDelete(record.sid)
    if (deleted) {
      notify(`已删除「${record.title || record.sid}」`, 'success')
      if (detail.value?.sid === record.sid) {
        drawerOpen.value = false
        detail.value = null
        editing.value = false
        draft.value = null
      }
      await load()
    }
  } catch (e) {
    reportError(e, '删除记录失败')
  } finally {
    deletingSid.value = null
  }
}

/** 海报在应用内置弹窗中预览：后端下载图片返回 data URL，不再跳外部浏览器。 */
async function openPoster(rawUrl: string) {
  if (posterLoading.value) return
  posterLoading.value = true
  try {
    posterPreview.value = await api.previewPoster(normalizePosterURL(rawUrl))
  } catch (e) {
    reportError(e, '加载海报预览失败')
  } finally {
    posterLoading.value = false
  }
}

/** 点击海报归档缩略图：统一走网络下载（后端带 Referer + CDN 回退），不读本地文件。 */
async function openPosterRecord(p: PosterRecord) {
  if (posterLoading.value) return
  posterLoading.value = true
  try {
    posterPreview.value = await api.previewPoster(normalizePosterURL(p.originalUrl))
  } catch (e) {
    reportError(e, '加载海报预览失败')
  } finally {
    posterLoading.value = false
  }
}

/** 从海报 URL 提取图片名称（如 .../p2638827823.jpg -> p2638827823）作为缩略图主键。 */
function imageKeyId(rawUrl: string): string {
  const u = rawUrl.trim()
  if (!u) return ''
  const base = u.split('?')[0].split('#')[0]
  const name = base.slice(base.lastIndexOf('/') + 1)
  const dot = name.lastIndexOf('.')
  return dot > 0 ? name.slice(0, dot) : name
}

/** 缩略图 src：缩略图数据库中的 data URL；未生成或失败的返回空（显示占位）。 */
function thumbSrc(p: PosterRecord): string {
  const id = imageKeyId(p.originalUrl)
  if (!id) return ''
  return thumbCache.value[id] ?? ''
}

/** 详情加载后懒生成缩略图：存在直接返回，不存在则下载原图缩放后入库（fire-and-forget）。 */
async function loadThumbs(list: PosterRecord[]) {
  for (const p of list) {
    const id = imageKeyId(p.originalUrl)
    if (!id || thumbCache.value[id] !== undefined || thumbFailed.value.has(id)) continue
    try {
      const dataUrl = await api.ensureThumbnail(id, p.originalUrl)
      thumbCache.value = { ...thumbCache.value, [id]: dataUrl }
    } catch {
      thumbFailed.value.add(id)
    }
  }
}

function onThumbError(p: PosterRecord) {
  const id = imageKeyId(p.originalUrl)
  if (id) thumbFailed.value.add(id)
}

/** 头部海报 URL：在归档海报与主 posterUrl 中优先选竖图（高度 > 宽度），否则用第一张。 */
const headerPosterUrl = computed(() => {
  const candidates = [
    ...(detail.value?.posters?.map((p) => p.originalUrl) ?? []),
    ...(detail.value?.posterUrl ? [detail.value.posterUrl] : []),
  ].filter(Boolean)
  const portrait = candidates.filter((u) => isPortraitImage(u))
  return portrait[0] ?? candidates[0] ?? ''
})

/** 从缩略图数据库记录的宽高判断是否竖图；无记录返回 false。 */
const thumbMetaCache = ref<Record<string, ThumbRecord | null>>({})

function isPortraitImage(rawUrl: string): boolean {
  const id = imageKeyId(rawUrl)
  if (!id) return false
  const rec = thumbMetaCache.value[id]
  return !!rec && rec.height > rec.width
}

async function probeThumbMeta(rawUrl: string) {
  const id = imageKeyId(rawUrl)
  if (!id || thumbMetaCache.value[id] !== undefined) return
  try {
    thumbMetaCache.value = { ...thumbMetaCache.value, [id]: await api.getThumbMeta(id) }
  } catch {
    thumbMetaCache.value = { ...thumbMetaCache.value, [id]: null }
  }
  // 元数据就绪后头部选择可能变化，立即触发一次缩略图加载。
  void loadHeaderThumb()
}

/** 头部海报的缩略图 data URL；未生成或失败的返回空（显示占位）。 */
const headerThumbSrc = computed(() => {
  const id = imageKeyId(headerPosterUrl.value)
  return id ? thumbCache.value[id] ?? '' : ''
})

async function loadHeaderThumb() {
  const url = headerPosterUrl.value
  const id = imageKeyId(url)
  if (!id || thumbCache.value[id] !== undefined || thumbFailed.value.has(id)) return
  try {
    const dataUrl = await api.ensureThumbnail(id, url)
    thumbCache.value = { ...thumbCache.value, [id]: dataUrl }
  } catch {
    thumbFailed.value.add(id)
  }
}

function onHeaderThumbError() {
  const id = imageKeyId(headerPosterUrl.value)
  if (id) thumbFailed.value.add(id)
}

function closePosterPreview() {
  posterPreview.value = null
}

/** 旧数据可能缺少 scheme，打开前补全。 */
function normalizePosterURL(rawUrl: string): string {
  const u = rawUrl.trim()
  if (!u) return ''
  if (u.startsWith('//')) return `https:${u}`
  if (!u.includes('://')) return `https://${u}`
  return u
}

async function openFolder(path: string) {
  try {
    await api.openFolder(path)
  } catch (e) {
    reportError(e, '打开目录失败')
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
        <h1 class="page-title">历史记录</h1>
        <p class="page-subtitle">检索已整理影片、查看完整元数据、编辑与导入导出</p>
      </div>
      <div class="head-actions">
        <button class="btn btn-ghost btn-sm" type="button" :disabled="importing || exporting" @click="exportDatabase">
          <span v-if="exporting" class="spinner" />{{ exporting ? '导出中…' : '导出' }}
        </button>
        <button class="btn btn-ghost btn-sm" type="button" :disabled="importing || exporting" @click="importDatabase">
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
          <input v-model="keyword" class="input" placeholder="按片名、原名、SID 或目录检索…" spellcheck="false" />
        </div>
        <div class="field">
          <span class="field-label">排序</span>
          <select v-model="sortBy" class="select">
            <option value="newest">最近整理</option>
            <option value="rating">评分最高</option>
          </select>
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
        <h2 class="section-title">整理记录</h2>
        <span class="dim" style="font-size: 12px">{{ sorted.length }} 条</span>
      </div>
      <div class="table-wrap" style="max-height: 420px">
        <table class="data-table">
          <thead>
            <tr>
              <th style="min-width: 180px">片名</th>
              <th style="width: 70px">年份</th>
              <th style="width: 80px">评分</th>
              <th style="min-width: 240px">整理目录</th>
              <th style="width: 150px">整理时间</th>
              <th style="width: 130px">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in sorted" :key="r.sid">
              <td>
                <div class="movie-name">{{ r.title }}</div>
                <div class="cell-dim ellipsis" style="max-width: 240px">{{ r.originalTitle || r.sid }}</div>
              </td>
              <td class="mono cell-dim">{{ r.year || '—' }}</td>
              <td><span v-if="r.rating" class="score mono">{{ r.rating }}</span><span v-else class="dim">—</span></td>
              <td class="cell-dim ellipsis" style="max-width: 300px" :title="r.directoryPath">
                {{ r.directoryPath || '—' }}
              </td>
              <td class="cell-dim">{{ formatTime(r.createdAt) }}</td>
              <td>
                <div class="ops">
                  <button class="link-btn" type="button" @click="openDetail(r.sid)">详情</button>
                  <button v-if="r.directoryPath" class="link-btn" type="button" @click="openFolder(r.directoryPath)">
                    打开
                  </button>
                  <button
                    class="link-btn link-danger"
                    type="button"
                    :disabled="deletingSid === r.sid"
                    @click="removeRecord(r)"
                  >
                    {{ deletingSid === r.sid ? '删除中…' : '删除' }}
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="sorted.length === 0">
              <td colspan="6">
                <div class="empty-state">
                  <div class="empty-icon">◷</div>
                  <div>{{ keyword ? '没有匹配的记录' : '暂无整理记录，先在「电影批量整理」中执行一次任务' }}</div>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <Transition name="drawer">
      <div v-if="drawerOpen" class="drawer-mask" @click.self="drawerOpen = false">
        <aside class="drawer glass-card">
          <div class="drawer-head">
            <h2 class="section-title">{{ editing ? '编辑记录' : '影片详情' }}</h2>
            <div class="drawer-head-actions">
              <template v-if="!editing && detail">
                <button class="btn btn-sm" type="button" @click="startEdit">编辑</button>
              </template>
              <template v-else-if="draft">
                <button class="btn btn-sm" type="button" :disabled="saving" @click="saveEdit">
                  <span v-if="saving" class="spinner" />保存修改
                </button>
                <button class="btn btn-sm btn-ghost" type="button" :disabled="saving" @click="editing = false">取消</button>
              </template>
              <button class="btn btn-ghost btn-icon" type="button" @click="drawerOpen = false">×</button>
            </div>
          </div>
          <div v-if="detailLoading" class="drawer-loading">
            <span class="spinner" /> 正在加载详情…
          </div>

          <div v-else-if="draft" class="drawer-body">
            <div class="edit-grid">
              <label class="field"><span class="field-label">标题</span>
                <input v-model="draft.title" class="input" spellcheck="false" /></label>
              <label class="field"><span class="field-label">原名</span>
                <input v-model="draft.originalTitle" class="input" spellcheck="false" /></label>
              <label class="field"><span class="field-label">年份</span>
                <input v-model="draft.year" class="input" spellcheck="false" /></label>
              <label class="field"><span class="field-label">评分</span>
                <input v-model="draft.rating" class="input mono" spellcheck="false" /></label>
              <label class="field"><span class="field-label">IMDb ID</span>
                <input v-model="draft.imdbId" class="input mono" spellcheck="false" /></label>
              <label class="field"><span class="field-label">片长（分钟）</span>
                <input v-model.number="draft.runtime" type="number" min="0" class="input mono" /></label>
              <label class="field"><span class="field-label">国家</span>
                <input v-model="draft.country" class="input" spellcheck="false" /></label>
              <label class="field"><span class="field-label">语言</span>
                <input v-model="draft.language" class="input" spellcheck="false" /></label>
              <label class="field wide"><span class="field-label">整理目录</span>
                <input v-model="draft.directoryPath" class="input mono" spellcheck="false" /></label>
              <label class="field wide"><span class="field-label">导演（逗号分隔）</span>
                <input v-model="listDrafts.directors" class="input" spellcheck="false" /></label>
              <label class="field wide"><span class="field-label">主演（逗号分隔）</span>
                <input v-model="listDrafts.actors" class="input" spellcheck="false" /></label>
              <label class="field wide"><span class="field-label">类型（逗号分隔）</span>
                <input v-model="listDrafts.genres" class="input" spellcheck="false" /></label>
              <label class="field wide"><span class="field-label">上映日期（逗号分隔）</span>
                <input v-model="listDrafts.releaseDates" class="input" spellcheck="false" /></label>
              <label class="field wide"><span class="field-label">保留海报 URL（多个用 | 分隔）</span>
                <textarea v-model="draft.posterUrls" class="textarea mono" rows="3" spellcheck="false"
                  placeholder="https://img1.doubanio.com/...|https://img2.doubanio.com/..." /></label>
              <label class="field wide"><span class="field-label">简介</span>
                <textarea v-model="draft.description" class="textarea" rows="4" spellcheck="false" /></label>
              <div class="field wide">
                <span class="field-hint">获奖、海报记录与 SID 为只读，避免误改破坏数据关联。</span>
              </div>
            </div>
          </div>

          <div v-else-if="detail" class="drawer-body">
            <div class="detail-poster" @click="openPoster(headerPosterUrl)">
              <img v-if="headerThumbSrc" :src="headerThumbSrc" alt="海报"
                @error="onHeaderThumbError" />
              <div v-else class="poster-placeholder">◈</div>
            </div>
            <div class="detail-title">{{ detail.title }}</div>
            <div class="dim detail-sub">{{ detail.originalTitle || '—' }}</div>
            <div class="detail-grid">
              <div><span>评分</span><b class="mono accent">{{ detail.rating || '—' }}</b></div>
              <div><span>年份</span><b class="mono">{{ detail.year || '—' }}</b></div>
              <div><span>片长</span><b class="mono">{{ detail.runtime ? `${detail.runtime} 分钟` : '—' }}</b></div>
              <div><span>SID</span><b class="mono">{{ detail.sid }}</b></div>
            </div>
            <template v-for="(items, label) in {
              '导演': detail.directors, '主演': detail.actors,
              '类型': detail.genres, '上映日期': detail.releaseDates,
            }" :key="label">
              <div v-if="items?.length" class="detail-section">
                <div class="detail-label">{{ label }}</div>
                <div class="detail-value">{{ items.join(' / ') }}</div>
              </div>
            </template>
            <div v-if="detail.description" class="detail-section">
              <div class="detail-label">剧情简介</div>
              <div class="detail-value desc">{{ detail.description }}</div>
            </div>
            <div v-if="detail.posters?.length" class="detail-section">
              <div class="detail-label">海报归档（{{ detail.posters.length }}）</div>
              <div class="poster-wall">
                <button v-for="p in detail.posters" :key="p.id" type="button" class="poster-tile"
                  :title="p.title" @click="openPosterRecord(p)">
                  <img v-if="thumbSrc(p)" :src="thumbSrc(p)" :alt="p.title" loading="lazy"
                    @error="onThumbError(p)" />
                  <span v-else class="poster-tile-fallback">◈</span>
                </button>
              </div>
            </div>
            <div v-if="detail.directoryPath" class="detail-section">
              <div class="detail-label">整理目录</div>
              <div class="detail-value mono path">{{ detail.directoryPath }}</div>
            </div>
          </div>
          <div v-else class="empty-state">详情加载失败</div>
        </aside>
      </div>
    </Transition>

    <teleport to="body">
      <div v-if="posterPreview || posterLoading" class="poster-mask" @click.self="closePosterPreview">
        <div class="poster-modal">
          <div v-if="posterLoading" class="glass-card card-pad empty-state">
            <span class="spinner" /> 正在加载海报…
          </div>
          <template v-else>
            <div class="glass-card poster-frame">
              <img :src="posterPreview ?? ''" alt="海报预览" class="poster-image" />
            </div>
            <button class="btn btn-ghost poster-close" type="button" @click="closePosterPreview">关闭预览</button>
          </template>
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
.search-row .select {
  min-width: 150px;
}
.metric-grid.three {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}
.metric-card {
  animation: fadeInUp 0.45s var(--ease) both;
}
.movie-name {
  font-size: 13px;
  font-weight: 500;
}
.score {
  color: var(--gold-1);
  font-weight: 600;
  font-size: 14px;
}
.head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.drawer-head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.edit-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px 16px;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}
.field.wide {
  grid-column: 1 / -1;
}
.detail-poster {
  cursor: pointer;
}
.poster-tile {
  display: block;
  padding: 0;
  aspect-ratio: 2 / 3;
  border-radius: 6px;
  overflow: hidden;
  border: 1px solid var(--line);
  background: rgba(11, 15, 26, 0.6);
  cursor: pointer;
  transition: transform 0.2s var(--ease), border-color 0.2s;
}
.poster-tile:hover {
  transform: translateY(-3px);
  border-color: var(--gold-1);
}
.poster-tile-fallback {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 100%;
  font-size: 22px;
  color: var(--text-3);
}
.poster-tile img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.poster-wall {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 8px;
}
/* 海报内置预览弹窗：盖在详情抽屉（z-index 100）之上。 */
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
.link-btn.link-danger {
  color: #f87171;
}
.link-btn.link-danger:hover {
  color: #fca5a5;
}
.ops {
  display: flex;
  gap: 10px;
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
.drawer-mask {
  position: fixed;
  inset: 0;
  z-index: 100;
  background: rgba(4, 7, 14, 0.6);
  backdrop-filter: blur(3px);
  display: flex;
  justify-content: flex-end;
}
.drawer {
  width: 460px;
  max-width: 92vw;
  height: 100%;
  border-radius: 0;
  border-right: none;
  border-top: none;
  border-bottom: none;
  background: linear-gradient(160deg, rgba(28, 36, 56, 0.98), rgba(11, 15, 26, 0.98));
  display: flex;
  flex-direction: column;
  box-shadow: -20px 0 60px rgba(0, 0, 0, 0.5);
}
.drawer-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 20px 22px;
  border-bottom: 1px solid var(--line);
}
.drawer-body {
  flex: 1;
  overflow-y: auto;
  padding: 22px;
}
.drawer-loading {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 40px 22px;
  color: var(--text-2);
  font-size: 13px;
}
.detail-poster {
  width: 130px;
  height: 186px;
  border-radius: 10px;
  overflow: hidden;
  border: 1px solid var(--line);
  background: rgba(11, 15, 26, 0.6);
  margin-bottom: 18px;
}
.detail-poster img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.poster-placeholder {
  width: 100%;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 38px;
  color: var(--text-3);
}
.detail-title {
  font-size: 22px;
  font-weight: 600;
  line-height: 1.35;
}
.detail-sub {
  font-size: 12px;
  margin-top: 4px;
}
.detail-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 12px;
  margin: 20px 0;
  padding: 16px;
  border-radius: 12px;
  background: rgba(11, 15, 26, 0.5);
  border: 1px solid var(--line);
}
.detail-grid div {
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.detail-grid span {
  font-size: 11px;
  color: var(--text-3);
}
.detail-grid b {
  font-size: 14px;
  font-weight: 600;
}
.detail-section {
  margin-bottom: 18px;
}
.detail-label {
  font-size: 11px;
  color: var(--text-3);
  letter-spacing: 0.6px;
  margin-bottom: 7px;
}
.detail-value {
  font-size: 12.5px;
  line-height: 1.75;
  color: var(--text-1);
}
.detail-value.desc {
  color: var(--text-2);
}
.detail-value.path {
  font-size: 11px;
  word-break: break-all;
  user-select: text;
}
.drawer-enter-active,
.drawer-leave-active {
  transition: opacity 0.28s var(--ease);
}
.drawer-enter-active .drawer,
.drawer-leave-active .drawer {
  transition: transform 0.32s var(--ease);
}
.drawer-enter-from,
.drawer-leave-to {
  opacity: 0;
}
.drawer-enter-from .drawer,
.drawer-leave-to .drawer {
  transform: translateX(100%);
}
</style>
