export type ConflictStrategy = 'rename' | 'skip' | 'overwrite'

/** 将多个原始上传者名称统一映射为一个目标名称。 */
export interface UploaderRenameRule {
  from: string[]
  to: string
}

export interface AppConfig {
  movieFolder: string
  /** YouTube 归档源目录（!待整理），目标目录留空时在源目录下创建子文件夹 */
  youtubeSourceDir: string
  /** 上传者重命名规则：每组多个 from 映射到一个 to */
  uploaderRename: UploaderRenameRule[]
  directoryFormat: string
  recursive: boolean
  preferSourceDir: boolean
  archiveMove: boolean
  conflictStrategy: ConflictStrategy
  createRatingFile: boolean
  createSidFile: boolean
  downloadPosters: boolean
  /** 海报保存格式：none 不转换 / png / jpg，默认 jpg */
  posterFormat: 'none' | 'png' | 'jpg'
  fetchImdb: boolean
  /** 电影扫描器的文件识别与标题清洗规则（movie.yml） */
  extensions: string[]
  cleanupPatterns: string[]
  techPatterns: string[]
  languagePatterns: string[]
  /** 视频批量整理页扫描的视频文件扩展名（video.yml） */
  mediaVideoExtensions: string[]
  /** 缩略图最大高度（像素，JPEG 有损压缩）；0 表示默认 200 */
  thumbHeight: number
  configPath: string
  dataDir?: string
}

export interface MovieFileInfo {
  filePath: string
  movieName: string
  year: string
  extension: string
  rawFilename: string
}

/** 手动修正单个文件的解析结果：按 filePath 覆盖片名/年份。 */
export interface MovieInfoOverride {
  movieName: string
  year: string
}

export type ItemStatus = 'pending' | 'running' | 'success' | 'failed' | 'skipped'

export interface MovieRow extends MovieFileInfo {
  status: ItemStatus
  directory: string
  error: string
  sid: string
  title: string
  rating: string
  posterCount: number
}

export interface ProcessResult {
  filename: string
  filePath: string
  movieName: string
  year: string
  directory: string
  videoPath: string
  error: string
  success: boolean
  skipped: boolean
  sid: string
  title: string
  rating: string
  posterCount: number
}

export interface TaskProgress {
  total: number
  completed: number
  success: number
  failed: number
  current: string
  stage: string
  percent: number
}

export interface TaskSummary {
  total: number
  processed: number
  success: number
  failed: number
  elapsedMs: number
  cancelled: boolean
}

export type LogLevel = 'DEBUG' | 'INFO' | 'WARN' | 'ERROR'

export interface LogEntry {
  time: string
  level: LogLevel
  message: string
  source: string
}

export interface MovieRecord {
  id: number
  sid: string
  title: string
  originalTitle: string
  year: string
  rating: string
  ratingCount: number
  imdbId: string
  directoryPath: string
  posterUrl: string
  createdAt: string
  posterCount: number
}

export interface PosterRecord {
  id: number
  posterId: string
  title: string
  keyword: string
  region: string
  thumbnailUrl: string
  originalUrl: string
  localPath: string
  fileSize: number
  isDownloaded: boolean
}

export interface MovieDetail extends MovieRecord {
  aliases: string
  description: string
  country: string
  language: string
  runtime: number
  top250Rank: number
  shortCommentsCount: number
  reviewsCount: number
  posterUrls: string
  directors: string[]
  actors: string[]
  genres: string[]
  releaseDates: string[]
  awards: string[]
  similarMovies: string[]
  posters: PosterRecord[]
}

export interface HistoryStats {
  total: number
  averageRating: number
  posterTotal: number
}

export interface ImportResult {
  total: number
  imported: number
  skipped: number
}

/** 缩略图数据库记录：id 为图片名称（如 p2638827823），data 为 JPEG 字节（列表接口默认不含）。 */
export interface ThumbRecord {
  id: string
  mime: string
  width: number
  height: number
  data?: string
  sourceUrl: string
  fileSize: number
  createdAt: string
}

/** 缩略图库统计。 */
export interface ThumbStats {
  total: number
  totalBytes: number
  databasePath: string
}

export interface CacheSummary {
  key: string
  method: string
  url: string
  source: string
  purpose: string
  statusCode: number
  bodyBytes: number
  cachedAt: string
  expiresAt: string
}

export interface CacheEntry extends CacheSummary {
  header: Record<string, string>
  body: string
}

export interface CacheStats {
  count: number
  totalBodyBytes: number
}

export type YouTubeConflictAction = 'skip' | 'overwrite'

export interface YouTubeMovePlan {
  filename: string
  sourceDir: string
  /** 从文件名解析出的原始上传者名称 */
  uploader: string
  /** 应用重命名规则后的目标上传者名称 */
  destUploader: string
  /** 应用重命名规则后的目标文件名（上传者段已替换） */
  destFilename: string
  destDir: string
  destPath: string
}

export interface YouTubePlanResult {
  moves: YouTubeMovePlan[]
  conflicts: string[]
  unmatched: string[]
}

export interface MediaFileMeta {
  path: string
  dir: string
  filename: string
  sizeMB: number
  title: string
  comment: string
  newName: string
  renamable: boolean
  taggable: boolean
}

export const EVENT = {
  log: 'log',
  progress: 'progress',
  itemResult: 'item-result',
  taskDone: 'task-done',
  taskError: 'task-error',
} as const
