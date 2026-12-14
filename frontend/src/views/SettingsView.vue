<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watchEffect } from 'vue'
import { api } from '@/api'
import logoUrl from '@/assets/logo.svg'
import { settingsActive, settingsDirty, settingsSave, settingsSaving } from '@/store/settings'
import { notify, reportError } from '@/store/toast'
import type { AppConfig, UploaderRenameRule } from '@/types'

const props = defineProps<{ section: 'movie' | 'video' | 'youtube' }>()


const SECTION_META: Record<typeof props.section, { title: string; subtitle: string }> = {
  movie: { title: '设置 · 电影', subtitle: '目录、命名模板、扫描清洗规则与整理行为的全局配置' },
  video: { title: '设置 · 视频', subtitle: '视频批量整理页扫描的视频文件扩展名' },
  youtube: { title: '设置 · YouTube', subtitle: 'YouTube 归档源目录与上传者重命名规则' },
}

const cfg = ref<AppConfig | null>(null)
const saving = ref(false)
/** 视频整理扩展名的新增输入草稿。 */
const mediaExtDraft = ref('')
/** 电影扫描扩展名的新增输入草稿。 */
const scanExtDraft = ref('')
/** 各清洗规则组的新增输入草稿：cleanup / tech / language。 */
const patternDrafts = ref({ cleanup: '', tech: '', language: '' })
/** 原始名称输入框的本地草稿：保留用户输入的换行，保存时才解析为数组。 */
const fromDrafts = ref<string[]>([])
/** 最近一次加载/保存后的配置快照，用于判断是否需要显示保存按钮。 */
const savedSnapshot = ref('')

function parseFrom(text: string): string[] {
  return text.split(/[\n,，]/).map((s) => s.trim()).filter(Boolean)
}

/** 排除运行时路径字段，并把尚未同步的 from 草稿计入当前值。 */
function currentSnapshot(): string {
  if (!cfg.value) return ''
  const snapshot: Record<string, unknown> = { ...cfg.value }
  delete snapshot.configPath
  delete snapshot.dataDir
  snapshot.uploaderRename = renameRules().map((rule, i) => ({
    ...rule,
    from: parseFrom(fromDrafts.value[i] ?? ''),
  }))
  return JSON.stringify(snapshot)
}

const isDirty = computed(() => !!cfg.value && currentSnapshot() !== savedSnapshot.value)

watchEffect(() => {
  settingsDirty.value = isDirty.value
  settingsSaving.value = saving.value
  settingsActive.value = true
})

onUnmounted(() => {
  settingsDirty.value = false
  settingsSaving.value = false
  settingsActive.value = false
  settingsSave.value = null
})

const boolFlags = computed(() => [
  { key: 'recursive' as const, label: '递归扫描子目录', hint: '关闭后只处理所选目录的第一层' },
  { key: 'preferSourceDir' as const, label: '目录跟随视频文件', hint: '开启后整理目录优先创建在原视频文件所在目录' },
  { key: 'downloadPosters' as const, label: '下载官方海报', hint: '筛选高清官方海报并保存到整理目录' },
  { key: 'fetchImdb' as const, label: '获取 IMDb 评分', hint: '生成 IMDB x.x.txt 评分文件' },
  { key: 'createRatingFile' as const, label: '生成评分文件', hint: '生成 {豆瓣评分}.txt' },
  { key: 'createSidFile' as const, label: '生成 SID 详情文件', hint: '写入影片完整元数据文本' },
])

const preview = computed(() => {
  const fmt = cfg.value?.directoryFormat ?? '{chinese_title}.{english_title}.{year}'
  return fmt
    .replaceAll('{chinese_title}', '肖申克的救赎')
    .replaceAll('{english_title}', 'The.Shawshank.Redemption')
    .replaceAll('{year}', '1994')
    .replace(/\.{2,}/g, '.')
    .replace(/\.+$/, '')
})

type ScanRuleKey = 'extensions' | 'cleanupPatterns' | 'techPatterns' | 'languagePatterns'

/** 电影扫描规则的可编辑分组：每组一个 yaml 键与界面标题。 */
const scanRuleGroups = computed<{ key: ScanRuleKey; label: string; hint: string; items: string[] }[]>(() => [
  { key: 'extensions', label: '扩展名', hint: '扫描器识别的视频文件类型，按小写、带点保存', items: cfg.value?.extensions ?? [] },
  { key: 'cleanupPatterns', label: '清洗规则', hint: '从文件名中删除的噪声片段（分辨率、片源、网站标记等）', items: cfg.value?.cleanupPatterns ?? [] },
  { key: 'techPatterns', label: '编码格式', hint: '编码/封装技术关键词（X264、HEVC 等）', items: cfg.value?.techPatterns ?? [] },
  { key: 'languagePatterns', label: '语言标签', hint: '音轨、字幕与版本标记（国语、中字、双语等）', items: cfg.value?.languagePatterns ?? [] },
])

function scanRuleItems(key: ScanRuleKey): string[] {
  return cfg.value?.[key] ?? []
}

function setScanRuleItem(key: ScanRuleKey, index: number, value: string) {
  if (!cfg.value) return
  const next = [...scanRuleItems(key)]
  next[index] = value
  cfg.value = { ...cfg.value, [key]: next }
}

function addScanRuleItem(key: ScanRuleKey) {
  if (!cfg.value) return
  let value = ''
  if (key === 'extensions') {
    value = scanExtDraft.value.trim().toLowerCase()
    if (!value) return
    if (!value.startsWith('.')) value = `.${value}`
    scanExtDraft.value = ''
  } else {
    const draftKey = key === 'cleanupPatterns' ? 'cleanup' : key === 'techPatterns' ? 'tech' : 'language'
    value = patternDrafts.value[draftKey].trim()
    if (!value) return
    patternDrafts.value = { ...patternDrafts.value, [draftKey]: '' }
  }
  cfg.value = { ...cfg.value, [key]: [...scanRuleItems(key), value] }
}

function removeScanRuleItem(key: ScanRuleKey, index: number) {
  if (!cfg.value) return
  const next = [...scanRuleItems(key)]
  next.splice(index, 1)
  cfg.value = { ...cfg.value, [key]: next }
}

onMounted(async () => {
  settingsSave.value = save
  try {
    cfg.value = await api.getConfig()
    resetFromDrafts()
    savedSnapshot.value = currentSnapshot()
  } catch (e) {
    reportError(e, '读取配置失败')
  }
})

async function chooseDir() {
  if (!cfg.value) return
  try {
    const picked = await api.selectDirectory(cfg.value.movieFolder)
    if (picked) cfg.value.movieFolder = picked
  } catch (e) {
    reportError(e, '选择目录失败')
  }
}

async function chooseYouTubeSourceDir() {
  if (!cfg.value) return
  try {
    const picked = await api.selectDirectory(cfg.value.youtubeSourceDir)
    if (picked) cfg.value.youtubeSourceDir = picked
  } catch (e) {
    reportError(e, '选择目录失败')
  }
}

async function save() {
  if (!cfg.value) return
  syncFromDrafts()
  saving.value = true
  try {
    cfg.value = await api.saveConfig(cfg.value)
    savedSnapshot.value = currentSnapshot()
    notify('配置已保存并立即生效', 'success')
  } catch (e) {
    reportError(e, '保存失败')
  } finally {
    saving.value = false
  }
}

async function restore() {
  try {
    cfg.value = await api.getDefaults()
    resetFromDrafts()
    notify('已载入内置默认值，点击「保存配置」后生效', 'info', 4200)
  } catch (e) {
    reportError(e, '恢复默认失败')
  }
}

function toggle(key: 'recursive' | 'preferSourceDir' | 'downloadPosters' | 'fetchImdb' | 'createRatingFile' | 'createSidFile' | 'archiveMove') {
  if (!cfg.value) return
  cfg.value = { ...cfg.value, [key]: !cfg.value[key] }
}

function renameRules(): UploaderRenameRule[] {
  return cfg.value?.uploaderRename ?? []
}

function resetFromDrafts() {
  fromDrafts.value = renameRules().map((rule) => rule.from.join('\n'))
}

function syncFromDrafts() {
  if (!cfg.value) return
  cfg.value.uploaderRename = renameRules().map((rule, i) => ({
    ...rule,
    from: (fromDrafts.value[i] ?? '')
      .split(/[\n,，]/)
      .map((s) => s.trim())
      .filter(Boolean),
  }))
}

function addRenameRule() {
  if (!cfg.value) return
  cfg.value = { ...cfg.value, uploaderRename: [...renameRules(), { to: '', from: [] }] }
  fromDrafts.value.push('')
}

function removeRenameRule(index: number) {
  if (!cfg.value) return
  const next = [...renameRules()]
  next.splice(index, 1)
  cfg.value = { ...cfg.value, uploaderRename: next }
  fromDrafts.value.splice(index, 1)
}

function addMediaExt() {
  if (!cfg.value) return
  const ext = mediaExtDraft.value.trim().toLowerCase()
  if (!ext) return
  const normalized = ext.startsWith('.') ? ext : `.${ext}`
  if (!cfg.value.mediaVideoExtensions.includes(normalized)) {
    cfg.value = { ...cfg.value, mediaVideoExtensions: [...cfg.value.mediaVideoExtensions, normalized] }
  }
  mediaExtDraft.value = ''
}

function removeMediaExt(index: number) {
  if (!cfg.value) return
  const next = [...cfg.value.mediaVideoExtensions]
  next.splice(index, 1)
  cfg.value = { ...cfg.value, mediaVideoExtensions: next }
}
</script>

<template>
  <div class="page-body fade-in-up">
    <div class="page-head">
      <div>
        <h1 class="page-title">{{ SECTION_META[props.section].title }}</h1>
        <p class="page-subtitle">{{ SECTION_META[props.section].subtitle }}</p>
      </div>
      <span class="badge-soft">YAML · 用户配置目录</span>
    </div>

    <template v-if="cfg">
      <section class="glass-card card-pad notice">
        <div class="notice-icon">i</div>
        <div>
          <div class="notice-title">配置持久化目录（configs）</div>
          <div class="mono notice-path">{{ cfg.configPath }}</div>
          <div class="field-hint">电影（含扫描清洗规则）/ 视频（整理扩展名）/ YouTube 分别存为该目录下的 movie.yml、video.yml、youtube.yml，首次运行由内置模板生成；也可直接编辑模板或此处文件，修改后重启应用或在此页保存即可生效。</div>
        </div>
        <button class="btn btn-ghost btn-sm" type="button" @click="restore">恢复默认</button>
      </section>

      <section v-if="props.section === 'movie'" class="glass-card card-pad">
        <h2 class="section-title" style="margin-bottom: 18px">路径与命名</h2>
        <div class="field">
          <span class="field-label">电影目录</span>
          <div class="input-group">
            <input v-model="cfg.movieFolder" class="input" placeholder="选择存放视频文件的目录…" spellcheck="false" />
            <button class="btn" type="button" @click="chooseDir">浏览…</button>
          </div>
          <span class="field-hint">整理目录与归档后的视频文件都会生成在此路径下；留空或目录不存在且无源文件时，回退到程序目录下的 downloads。</span>
        </div>
        <div class="divider" style="margin: 18px 0" />
        <div class="field">
          <span class="field-label">目录名模板</span>
          <input v-model="cfg.directoryFormat" class="input mono" spellcheck="false" />
          <div class="var-chips">
            <span class="var-chip mono">{chinese_title}</span>
            <span class="var-chip mono">{english_title}</span>
            <span class="var-chip mono">{year}</span>
          </div>
          <div class="preview-box">
            <span class="dim" style="font-size: 11px">实时预览</span>
            <div class="preview-name mono">{{ preview || '（模板为空）' }}</div>
          </div>
        </div>
      </section>

      <section v-if="props.section === 'youtube'" class="glass-card card-pad">
        <h2 class="section-title" style="margin-bottom: 18px">YouTube 归档源目录</h2>
        <div class="field">
          <span class="field-label">YouTube 归档源目录</span>
          <div class="input-group">
            <input v-model="cfg.youtubeSourceDir" class="input" placeholder="待整理的 YouTube 文件所在目录…" spellcheck="false" />
            <button class="btn" type="button" @click="chooseYouTubeSourceDir">浏览…</button>
          </div>
          <span class="field-hint">「YouTube 归档」页默认从这里扫描按 “上传者 - 标题” 命名的文件；目标目录留空时，直接在源目录下按上传者创建子文件夹。</span>
        </div>
        <div class="divider" style="margin: 18px 0" />
        <div class="field">
          <span class="field-label">上传者重命名</span>
          <span class="field-hint">将多个不同的原始名称统一为一个目标名称；归档时按目标名称创建子文件夹。留空或不完整的规则会被忽略。</span>
          <div class="rename-list">
            <div v-for="(rule, i) in cfg.uploaderRename ?? []" :key="i" class="rename-rule">
              <div class="rename-rule-head">
                <span class="rename-rule-index">规则 {{ i + 1 }}</span>
                <button class="link-more link-danger" type="button" @click="removeRenameRule(i)">删除</button>
              </div>
              <div class="rename-fields">
                <div>
                  <span class="rename-sub-label">目标名称（to）</span>
                  <input v-model="rule.to" class="input mono" placeholder="统一后的名称，如 abc" spellcheck="false" />
                </div>
                <div>
                  <span class="rename-sub-label">原始名称（from，每行一个）</span>
                  <textarea
                    v-model="fromDrafts[i]"
                    class="textarea mono rename-textarea"
                    placeholder="abc1&#10;abc2"
                    spellcheck="false"
                    rows="3"
                  />
                </div>
              </div>
            </div>
            <div v-if="!(cfg.uploaderRename ?? []).length" class="rename-empty">尚未配置规则，上传者名称将按原样使用。</div>
          </div>
          <button class="btn btn-sm" type="button" style="margin-top: 10px" @click="addRenameRule">+ 添加重命名规则</button>
        </div>
      </section>

      <div v-if="props.section === 'movie'" class="grid-2">
        <section class="glass-card card-pad">
          <h2 class="section-title" style="margin-bottom: 6px">整理行为</h2>
          <p class="field-hint" style="margin-bottom: 16px">这些开关同时影响电影批量整理与电影指定整理。</p>
          <div class="flag-list">
            <div v-for="f in boolFlags" :key="f.key" class="flag-row">
              <div>
                <div class="flag-label">{{ f.label }}</div>
                <div class="field-hint">{{ f.hint }}</div>
              </div>
              <div class="switch" :class="{ 'is-on': !!cfg[f.key] }" @click="toggle(f.key)">
                <span class="switch-track" />
              </div>
            </div>
          </div>
          <div class="field" style="margin-top: 18px">
            <span class="field-label">海报图片格式</span>
            <select v-model="cfg.posterFormat" class="select" :disabled="!cfg.downloadPosters">
              <option value="none">不转换（保留原始格式）</option>
              <option value="png">PNG</option>
              <option value="jpg">JPG</option>
            </select>
            <span class="field-hint">下载的海报会自动转换成所选格式保存；JPG 以 90% 质量重编码。</span>
          </div>
          <div class="field" style="margin-top: 18px">
            <span class="field-label">缩略图最大高度（像素）</span>
            <input v-model.number="cfg.thumbHeight" type="number" min="0" step="10" class="input mono" />
            <span class="field-hint">历史记录海报归档与缩略图库使用的缩略图高度上限，JPEG 有损压缩；0 表示使用默认 200。</span>
          </div>
        </section>

        <section class="glass-card card-pad">
          <h2 class="section-title" style="margin-bottom: 6px">归档移动</h2>
          <p class="field-hint" style="margin-bottom: 16px">
            开启后，整理成功会把源视频文件移动进生成的目录；同盘直接移动，跨盘使用校验复制。
          </p>
          <div class="flag-row archive-switch">
            <div>
              <div class="flag-label">归档移动视频</div>
              <div class="field-hint">默认关闭，不会改动原视频文件</div>
            </div>
            <div class="switch" :class="{ 'is-on': cfg.archiveMove }" @click="toggle('archiveMove')">
              <span class="switch-track" />
            </div>
          </div>
          <div class="field" style="margin-top: 18px">
            <span class="field-label">同名冲突策略</span>
            <select v-model="cfg.conflictStrategy" class="select" :disabled="!cfg.archiveMove">
              <option value="rename">自动重命名（追加 _1、_2…）</option>
              <option value="skip">跳过，保留源文件</option>
              <option value="overwrite">覆盖目标文件</option>
            </select>
          </div>
          <div class="archive-note" :class="{ active: cfg.archiveMove }">
            <span class="dot" />
            {{ cfg.archiveMove ? '归档移动已开启，请确认目标磁盘空间充足' : '归档移动已关闭，仅生成目录与元数据文件' }}
          </div>
        </section>
      </div>

      <section v-if="props.section === 'movie'" class="glass-card card-pad">
        <h2 class="section-title" style="margin-bottom: 6px">电影扫描规则（movie.yml）</h2>
        <p class="field-hint" style="margin-bottom: 16px">批量整理 / 指定整理扫描文件时使用的识别与标题清洗规则，正则语法为 Go RE2。</p>
        <div v-for="g in scanRuleGroups" :key="g.key" class="scan-rule-group">
          <div class="scan-rule-head">
            <div>
              <span class="scan-rule-label">{{ g.label }}（{{ g.items.length }}）</span>
              <span class="field-hint scan-rule-hint">{{ g.hint }}</span>
            </div>
          </div>
          <div class="scan-rule-list">
            <div v-for="(item, i) in g.items" :key="i" class="scan-rule-row">
              <input
                :value="item"
                class="input mono scan-rule-input"
                spellcheck="false"
                @input="setScanRuleItem(g.key, i, ($event.target as HTMLInputElement).value)"
              />
              <button class="link-more link-danger" type="button" @click="removeScanRuleItem(g.key, i)">删除</button>
            </div>
            <div v-if="!g.items.length" class="rename-empty">该分组为空，扫描将不使用此类规则。</div>
          </div>
          <div class="input-group scan-rule-add">
            <input
              v-if="g.key === 'extensions'"
              v-model="scanExtDraft"
              class="input mono"
              placeholder=".mkv"
              spellcheck="false"
              @keyup.enter="addScanRuleItem(g.key)"
            />
            <textarea
              v-else
              v-model="patternDrafts[g.key === 'cleanupPatterns' ? 'cleanup' : g.key === 'techPatterns' ? 'tech' : 'language']"
              class="textarea mono scan-rule-textarea"
              placeholder="正则表达式，每行一条"
              spellcheck="false"
              rows="2"
            />
            <button class="btn btn-sm" type="button" @click="addScanRuleItem(g.key)">+ 添加</button>
          </div>
        </div>
      </section>

      <section v-if="props.section === 'video'" class="glass-card card-pad">
        <h2 class="section-title" style="margin-bottom: 12px">视频文件扩展名</h2>
        <p class="field-hint" style="margin-bottom: 14px">「视频批量整理」页扫描与批量重命名时识别的视频文件类型（video.yml 的 media_extensions），按小写、带点保存。</p>
        <div class="ext-editor">
          <div v-for="(ext, i) in cfg.mediaVideoExtensions" :key="i" class="ext-chip-row">
            <span class="ext-chip mono">{{ ext }}</span>
            <button class="link-more link-danger" type="button" @click="removeMediaExt(i)">删除</button>
          </div>
        </div>
        <div v-if="!cfg.mediaVideoExtensions.length" class="rename-empty">尚未配置扩展名，扫描将为空。</div>
        <div class="input-group ext-add">
          <input v-model="mediaExtDraft" class="input mono" placeholder=".mkv" spellcheck="false" @keyup.enter="addMediaExt" />
          <button class="btn btn-sm" type="button" @click="addMediaExt">+ 添加扩展名</button>
        </div>
      </section>

      <section class="glass-card card-pad about-card">
        <img :src="logoUrl" alt="Cine Sort" class="about-logo" />
        <div class="about-text">
          <div class="about-name">Cine Sort</div>
          <div class="field-hint">电影整理工作台 · Wails 3.1.0 + Vue 3 + TypeScript</div>
        </div>
        <div class="grow" />
        <span class="dim mono" style="font-size: 11px; margin-right: 16px">v1.0.0</span>
      </section>
    </template>

    <div v-else class="glass-card card-pad empty-state">
      <span class="spinner" /> 正在加载配置…
    </div>
  </div>
</template>

<style scoped>
.notice {
  display: flex;
  align-items: center;
  gap: 14px;
  background: linear-gradient(120deg, rgba(56, 189, 248, 0.09), rgba(20, 27, 45, 0.7));
}
.notice-icon {
  width: 28px;
  height: 28px;
  flex: none;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  color: var(--sky);
  border: 1px solid rgba(56, 189, 248, 0.4);
  font-size: 14px;
  font-weight: 600;
}
.notice-title {
  font-size: 12px;
  color: var(--text-2);
}
.notice-path {
  font-size: 11px;
  color: var(--text-1);
  margin: 3px 0;
  word-break: break-all;
  user-select: text;
}
.var-chips {
  display: flex;
  gap: 8px;
  margin-top: 10px;
  flex-wrap: wrap;
}
.var-chip {
  font-size: 11px;
  padding: 4px 9px;
  border-radius: 6px;
  color: var(--sky);
  background: var(--sky-dim);
  border: 1px solid rgba(56, 189, 248, 0.2);
}
.preview-box {
  margin-top: 14px;
  padding: 14px 16px;
  border-radius: 10px;
  border: 1px dashed rgba(245, 184, 65, 0.35);
  background: rgba(245, 184, 65, 0.05);
}
.preview-name {
  margin-top: 7px;
  font-size: 14px;
  color: var(--gold-1);
  word-break: break-all;
}
.flag-list {
  display: flex;
  flex-direction: column;
  gap: 15px;
}
.flag-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
}
.flag-label {
  font-size: 13px;
  margin-bottom: 3px;
}
.archive-note {
  display: flex;
  align-items: center;
  gap: 9px;
  margin-top: 16px;
  padding: 11px 13px;
  border-radius: 9px;
  font-size: 11.5px;
  color: var(--text-2);
  background: rgba(11, 15, 26, 0.5);
  border: 1px solid var(--line);
}
.archive-note .dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--text-3);
  flex: none;
}
.archive-note.active {
  color: var(--gold-1);
  border-color: rgba(245, 184, 65, 0.3);
  background: rgba(245, 184, 65, 0.07);
}
.archive-note.active .dot {
  background: var(--gold-1);
  box-shadow: 0 0 8px var(--gold-1);
}
.ext-editor {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.ext-chip-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: 8px;
  background: rgba(148, 163, 184, 0.09);
  border: 1px solid var(--line);
}
.ext-add {
  max-width: 320px;
  margin-top: 12px;
}
.ext-chip {
  font-size: 11px;
  padding: 4px 9px;
  border-radius: 6px;
  background: rgba(148, 163, 184, 0.09);
  border: 1px solid var(--line);
  color: var(--text-2);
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
.scan-rule-group {
  margin-bottom: 20px;
}
.scan-rule-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 8px;
}
.scan-rule-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--gold-1);
  margin-right: 8px;
}
.scan-rule-hint {
  font-size: 11px;
}
.scan-rule-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 260px;
  overflow-y: auto;
  padding-right: 4px;
}
.scan-rule-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.scan-rule-input {
  flex: 1;
  min-width: 0;
  font-size: 11.5px;
  padding: 6px 10px;
}
.scan-rule-add {
  margin-top: 8px;
  align-items: flex-start;
}
.scan-rule-textarea {
  flex: 1;
  min-width: 0;
  min-height: 44px;
  font-size: 11.5px;
}
.about-card {
  display: flex;
  align-items: center;
  gap: 16px;
}
.about-logo {
  width: 46px;
  height: 46px;
  border-radius: 12px;
  box-shadow: 0 6px 18px rgba(245, 184, 65, 0.2);
}
.about-name {
  font-size: 16px;
  font-weight: 600;
}
.rename-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-top: 12px;
}
.rename-rule {
  padding: 12px 14px;
  border-radius: 9px;
  background: rgba(6, 10, 18, 0.5);
  border: 1px solid var(--line);
}
.rename-rule-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
}
.rename-rule-index {
  font-size: 11px;
  color: var(--gold-1);
}
.rename-fields {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr);
  gap: 12px;
}
.rename-sub-label {
  display: block;
  font-size: 11px;
  color: var(--text-2);
  margin-bottom: 6px;
}
.rename-textarea {
  min-height: 68px;
  font-family: inherit;
}
.rename-empty {
  font-size: 11.5px;
  color: var(--text-3);
  padding: 4px 0;
}
.link-more.link-danger {
  color: #f87171;
}
.link-more.link-danger:hover {
  color: #fca5a5;
}
@media (max-width: 720px) {
  .rename-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
