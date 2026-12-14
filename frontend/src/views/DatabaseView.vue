<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api } from '@/api'
import { notify, reportError } from '@/store/toast'
import type { MovieDetail, MovieRecord } from '@/types'

const records = ref<MovieRecord[]>([])
const keyword = ref('')
const loading = ref(false)
const exporting = ref(false)
const importing = ref(false)

const selected = ref<MovieDetail | null>(null)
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

const posterCountOf = (sid: string) =>
  records.value.find((r) => r.sid === sid)?.posterCount ?? 0

const emptyResult = computed(() => !loading.value && records.value.length === 0)

onMounted(() => void refresh())

async function refresh() {
  loading.value = true
  try {
    records.value = await api.listHistory(keyword.value)
  } catch (e) {
    reportError(e, '读取数据库失败')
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
    await refresh()
  } catch (e) {
    reportError(e, '导入失败')
  } finally {
    importing.value = false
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

async function openDetail(record: MovieRecord) {
  try {
    selected.value = await api.databaseDetail(record.sid)
    editing.value = false
    draft.value = null
  } catch (e) {
    reportError(e, '读取详情失败')
  }
}

function startEdit() {
  if (!selected.value) return
  draft.value = { ...selected.value }
  listDrafts.value = {
    directors: joinList(selected.value.directors),
    actors: joinList(selected.value.actors),
    genres: joinList(selected.value.genres),
    releaseDates: joinList(selected.value.releaseDates),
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
    selected.value = saved
    editing.value = false
    draft.value = null
    notify('记录已更新', 'success')
    await refresh()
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
      if (selected.value?.sid === record.sid) {
        selected.value = null
        editing.value = false
        draft.value = null
      }
      await refresh()
    }
  } catch (e) {
    reportError(e, '删除记录失败')
  } finally {
    deletingSid.value = null
  }
}

/** 海报在应用内置窗口中预览：后端下载图片返回 data URL，不再跳外部浏览器。 */
const posterPreview = ref<string | null>(null)
const posterLoading = ref(false)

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

function closeDetail() {
  selected.value = null
  editing.value = false
  draft.value = null
}
</script>

<template>
  <div class="page-body fade-in-up">
    <div class="page-head">
      <div>
        <h1 class="page-title">数据库管理</h1>
        <p class="page-subtitle">查看、修改与删除已整理影片的元数据（不支持新增）</p>
      </div>
      <div class="row">
        <input v-model="keyword" class="input search-input" placeholder="按标题 / SID / 目录搜索…" spellcheck="false" @keyup.enter="refresh" />
        <button class="btn" type="button" @click="refresh">搜索</button>
        <span class="toolbar-sep" />
        <button class="btn" type="button" :disabled="importing || exporting" @click="exportDatabase">
          <span v-if="exporting" class="spinner" />{{ exporting ? '导出中…' : '导出' }}
        </button>
        <button class="btn" type="button" :disabled="importing || exporting" @click="importDatabase">
          <span v-if="importing" class="spinner" />{{ importing ? '导入中…' : '导入' }}
        </button>
      </div>
    </div>

    <section class="glass-card">
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>SID</th>
              <th>标题</th>
              <th>年份</th>
              <th>评分</th>
              <th>目录</th>
              <th>海报</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="loading">
              <td colspan="7"><span class="spinner" /> 加载中…</td>
            </tr>
            <tr v-for="r in records" :key="r.sid">
              <td class="mono cell-dim">{{ r.sid }}</td>
              <td>{{ r.title }}<span v-if="r.originalTitle" class="cell-dim"> · {{ r.originalTitle }}</span></td>
              <td class="cell-dim">{{ r.year }}</td>
              <td class="mono">{{ r.rating }}</td>
              <td class="mono cell-dim path-cell" :title="r.directoryPath">{{ r.directoryPath }}</td>
              <td class="cell-dim">{{ posterCountOf(r.sid) }}</td>
              <td>
                <div class="row-actions">
                  <button class="link-more" type="button" @click="openDetail(r)">详情</button>
                  <button
                    class="link-more link-danger"
                    type="button"
                    :disabled="deletingSid === r.sid"
                    @click="removeRecord(r)"
                  >
                    {{ deletingSid === r.sid ? '删除中…' : '删除' }}
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="emptyResult">
              <td colspan="7" class="cell-dim">没有匹配的记录</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <teleport to="body">
      <div v-if="posterPreview || posterLoading" class="modal-mask poster-mask" @click.self="closePosterPreview">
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

    <teleport to="body">
      <div v-if="selected" class="modal-mask" @click.self="closeDetail">
        <div class="modal glass-card card-pad">
          <template v-if="!editing">
            <div class="modal-head">
              <h2 class="section-title">{{ selected.title }}</h2>
              <div class="row-actions">
                <button class="btn btn-sm" type="button" @click="startEdit">编辑</button>
                <button class="btn btn-sm btn-ghost" type="button" @click="closeDetail">关闭</button>
              </div>
            </div>
            <div class="detail-grid">
              <div class="kv"><span class="field-label">SID</span><span class="mono">{{ selected.sid }}</span></div>
              <div class="kv"><span class="field-label">年份</span><span>{{ selected.year }}</span></div>
              <div class="kv"><span class="field-label">评分</span><span class="mono">{{ selected.rating }}</span></div>
              <div class="kv"><span class="field-label">IMDb</span><span class="mono">{{ selected.imdbId || '—' }}</span></div>
              <div class="kv wide"><span class="field-label">整理目录</span><span class="mono">{{ selected.directoryPath || '—' }}</span></div>
              <div class="kv wide"><span class="field-label">导演</span><span>{{ joinList(selected.directors) || '—' }}</span></div>
              <div class="kv wide"><span class="field-label">主演</span><span>{{ joinList(selected.actors) || '—' }}</span></div>
              <div class="kv wide"><span class="field-label">类型</span><span>{{ joinList(selected.genres) || '—' }}</span></div>
              <div class="kv wide"><span class="field-label">上映日期</span><span>{{ joinList(selected.releaseDates) || '—' }}</span></div>
              <div class="kv wide"><span class="field-label">获奖</span><span>{{ joinList(selected.awards) || '—' }}</span></div>
              <div class="kv wide"><span class="field-label">保留海报 URL</span>
                <span class="desc poster-list" v-if="selected.posterUrls">
                  <button
                    v-for="(u, i) in selected.posterUrls.split('|').filter(Boolean)"
                    :key="i"
                    class="poster-link mono"
                    type="button"
                    :title="u"
                    @click="openPoster(u)"
                  >
                    {{ u }}
                  </button>
                </span>
                <span v-else>—</span>
              </div>
              <div class="kv wide"><span class="field-label">简介</span><span class="desc">{{ selected.description || '—' }}</span></div>
              <div class="kv wide"><span class="field-label">海报记录</span><span>{{ selected.posters.length }} 条（只读）</span></div>
            </div>
          </template>

          <template v-else-if="draft">
            <div class="modal-head">
              <h2 class="section-title">编辑记录 · SID {{ draft.sid }}</h2>
              <div class="row-actions">
                <button class="btn btn-sm" type="button" :disabled="saving" @click="saveEdit">
                  <span v-if="saving" class="spinner" />保存修改
                </button>
                <button class="btn btn-sm btn-ghost" type="button" :disabled="saving" @click="editing = false">取消</button>
              </div>
            </div>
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
                <span class="field-hint">获奖（{{ selected.awards.length }}）、海报记录（{{ selected.posters.length }}）与 SID 为只读，避免误改破坏数据关联。</span>
              </div>
            </div>
          </template>
        </div>
      </div>
    </teleport>
  </div>
</template>

<style scoped>
.search-input {
  width: 280px;
}
.row-actions {
  display: flex;
  align-items: center;
  gap: 12px;
}
.path-cell {
  max-width: 280px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.link-more {
  border: none;
  background: transparent;
  padding: 0;
  font-size: 12px;
  font-family: inherit;
  color: var(--sky);
  cursor: pointer;
}
.link-more:hover {
  text-decoration: underline;
}
.link-more.link-danger {
  color: #f87171;
}
.link-more.link-danger:hover {
  color: #fca5a5;
}
.modal-mask {
  position: fixed;
  inset: 0;
  z-index: 120;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(5, 8, 15, 0.6);
  backdrop-filter: blur(6px);
}
/* 海报预览必须盖在详情弹窗（z-index 120）之上。 */
.poster-mask {
  z-index: 140;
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
.modal {
  width: min(720px, calc(100vw - 48px));
  max-height: calc(100vh - 120px);
  overflow-y: auto;
}
.modal-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 18px;
}
.detail-grid,
.edit-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px 20px;
}
.kv {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 13px;
  min-width: 0;
}
.kv.wide {
  grid-column: 1 / -1;
}
.desc {
  line-height: 1.7;
  white-space: pre-wrap;
  user-select: text;
}
.poster-link {
  border: none;
  background: transparent;
  padding: 2px 0;
  font-size: inherit;
  font-family: inherit;
  color: var(--sky);
  cursor: pointer;
  word-break: break-all;
  text-align: left;
}
.poster-link:hover {
  color: var(--gold-1);
  text-decoration: underline;
}
.desc .poster-link {
  display: block;
  width: fit-content;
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
</style>
