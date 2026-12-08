/**
 * 定时备份可视化计划 ↔ 5 段标准 Cron 表达式双向转换与时间格式化工具。
 *
 * 设计原则：
 * - 后端数据库与调度器继续使用标准 5 段 Cron（分 时 日 月 周），保持协议与旧配置完全兼容；
 * - 常见频率（每天 / 每周 / 每月 / 每隔几小时）由直观控件生成，杜绝手写 Cron 填错；
 * - 历史复杂表达式自动回退到「自定义 Cron」模式，绝不静默丢弃或改写原有规则；
 * - 预览时间按 Hub 服务器偏移量格式化，让用户在任意浏览器时区下都能直接看到服务器触发时刻。
 */

export type ScheduleMode = 'daily' | 'weekly' | 'monthly' | 'interval' | 'custom'

export interface ScheduleFormState {
  mode: ScheduleMode
  hour: number
  minute: number
  /** 0=周日, 1=周一 ... 6=周六（已去重升序） */
  weekdays: number[]
  /** 1..31 */
  monthDay: number
  /** 每隔 N 小时（1, 2, 3, 4, 6, 8, 12） */
  intervalHours: number
  /** 自定义模式下的原始 5 段 Cron */
  customCron: string
}

export const INTERVAL_HOUR_OPTIONS = [1, 2, 3, 4, 6, 8, 12] as const

export const WEEKDAY_OPTIONS: ReadonlyArray<{ value: number; label: string; short: string }> = [
  { value: 1, label: '周一', short: '一' },
  { value: 2, label: '周二', short: '二' },
  { value: 3, label: '周三', short: '三' },
  { value: 4, label: '周四', short: '四' },
  { value: 5, label: '周五', short: '五' },
  { value: 6, label: '周六', short: '六' },
  { value: 0, label: '周日', short: '日' }
]

const WEEKDAY_NAMES: Record<number, string> = {
  0: '周日',
  1: '周一',
  2: '周二',
  3: '周三',
  4: '周四',
  5: '周五',
  6: '周六'
}

function pad2(n: number): string {
  return String(Math.trunc(n)).padStart(2, '0')
}

function clampInt(n: number, min: number, max: number, fallback: number): number {
  if (!Number.isFinite(n)) return fallback
  const v = Math.trunc(n)
  if (v < min) return min
  if (v > max) return max
  return v
}

function normalizeWeekdays(list: number[]): number[] {
  const uniq = new Set<number>()
  for (const item of list) {
    if (!Number.isFinite(item)) continue
    const v = Math.trunc(item) === 7 ? 0 : Math.trunc(item)
    if (v >= 0 && v <= 6) uniq.add(v)
  }
  if (uniq.size === 0) return [0]
  // 展示与序列化顺序：周一..周六, 周日
  const order = [1, 2, 3, 4, 5, 6, 0]
  return order.filter((d) => uniq.has(d))
}

function parsePlainInt(raw: string, min: number, max: number): number | null {
  if (!/^\d+$/.test(raw)) return null
  const v = Number(raw)
  if (!Number.isInteger(v) || v < min || v > max) return null
  return v
}

/** 构造默认可视化计划状态（每天 03:00）。 */
export function defaultScheduleFormState(): ScheduleFormState {
  return {
    mode: 'daily',
    hour: 3,
    minute: 0,
    weekdays: [0],
    monthDay: 1,
    intervalHours: 6,
    customCron: '0 3 * * *'
  }
}

/** 将可视化表单状态编译为 5 段标准 Cron 表达式（分 时 日 月 周）。 */
export function buildCronFromState(state: ScheduleFormState): string {
  const minute = clampInt(state.minute, 0, 59, 0)
  const hour = clampInt(state.hour, 0, 23, 3)

  switch (state.mode) {
    case 'daily':
      return `${minute} ${hour} * * *`
    case 'weekly': {
      const days = normalizeWeekdays(state.weekdays)
      return `${minute} ${hour} * * ${days.join(',')}`
    }
    case 'monthly': {
      const day = clampInt(state.monthDay, 1, 31, 1)
      return `${minute} ${hour} ${day} * *`
    }
    case 'interval': {
      const step = INTERVAL_HOUR_OPTIONS.includes(state.intervalHours as (typeof INTERVAL_HOUR_OPTIONS)[number])
        ? state.intervalHours
        : 6
      return step === 1 ? `${minute} * * * *` : `${minute} */${step} * * *`
    }
    case 'custom':
    default:
      return state.customCron.trim()
  }
}

/**
 * 将已保存的 5 段 Cron 表达式反解为可视化表单状态。
 * 能无损映射到 daily / weekly / monthly / interval 时自动选中对应可视化模式；
 * 其余复杂表达式（例如限定月份、多小时点、分钟步长）落入 custom 模式原样保留。
 */
export function parseCronToState(expr: string): ScheduleFormState {
  const base = defaultScheduleFormState()
  const trimmed = expr.trim()
  if (!trimmed) return base
  base.customCron = trimmed

  const fields = trimmed.split(/\s+/)
  if (fields.length !== 5) {
    return { ...base, mode: 'custom' }
  }
  const [minRaw, hourRaw, domRaw, monthRaw, dowRaw] = fields
  const minute = parsePlainInt(minRaw, 0, 59)
  if (minute === null || monthRaw !== '*') {
    return { ...base, mode: 'custom' }
  }

  // 每隔 N 小时：<min> * * * * 或 <min> */N * * *
  if (domRaw === '*' && dowRaw === '*') {
    if (hourRaw === '*') {
      return { ...base, mode: 'interval', minute, intervalHours: 1 }
    }
    const stepMatch = /^\*\/(\d+)$/.exec(hourRaw)
    if (stepMatch) {
      const step = Number(stepMatch[1])
      if (INTERVAL_HOUR_OPTIONS.includes(step as (typeof INTERVAL_HOUR_OPTIONS)[number])) {
        return { ...base, mode: 'interval', minute, intervalHours: step }
      }
      return { ...base, mode: 'custom' }
    }
  }

  const hour = parsePlainInt(hourRaw, 0, 23)
  if (hour === null) {
    return { ...base, mode: 'custom' }
  }

  // 每天：<min> <hour> * * *
  if (domRaw === '*' && dowRaw === '*') {
    return { ...base, mode: 'daily', hour, minute }
  }

  // 每月某日：<min> <hour> <day> * *
  if (dowRaw === '*') {
    const day = parsePlainInt(domRaw, 1, 31)
    if (day !== null) {
      return { ...base, mode: 'monthly', hour, minute, monthDay: day }
    }
    return { ...base, mode: 'custom' }
  }

  // 每周指定星期：<min> <hour> * * <d1,d2,...>（支持 0..7 及 a-b 区间）
  if (domRaw === '*') {
    const days: number[] = []
    let valid = true
    for (const part of dowRaw.split(',')) {
      if (part.includes('-')) {
        const bounds = part.split('-')
        if (bounds.length !== 2) {
          valid = false
          break
        }
        const a = parsePlainInt(bounds[0], 0, 7)
        const b = parsePlainInt(bounds[1], 0, 7)
        if (a === null || b === null || a > b) {
          valid = false
          break
        }
        for (let v = a; v <= b; v++) days.push(v === 7 ? 0 : v)
      } else {
        const v = parsePlainInt(part, 0, 7)
        if (v === null) {
          valid = false
          break
        }
        days.push(v === 7 ? 0 : v)
      }
    }
    if (valid && days.length > 0) {
      return { ...base, mode: 'weekly', hour, minute, weekdays: normalizeWeekdays(days) }
    }
  }

  return { ...base, mode: 'custom' }
}

/** 生成面向普通用户的中文规则摘要。 */
export function describeScheduleState(state: ScheduleFormState): string {
  const hm = `${pad2(clampInt(state.hour, 0, 23, 3))}:${pad2(clampInt(state.minute, 0, 59, 0))}`
  switch (state.mode) {
    case 'daily':
      return `每天 ${hm} 自动备份`
    case 'weekly': {
      const days = normalizeWeekdays(state.weekdays)
      if (days.length === 7) return `每天 ${hm} 自动备份`
      const text = days.map((d) => WEEKDAY_NAMES[d]).join('、')
      return `每${text} ${hm} 自动备份`
    }
    case 'monthly': {
      const day = clampInt(state.monthDay, 1, 31, 1)
      return `每月 ${day} 日 ${hm} 自动备份`
    }
    case 'interval': {
      const step = clampInt(state.intervalHours, 1, 12, 6)
      const min = pad2(clampInt(state.minute, 0, 59, 0))
      return step === 1 ? `每小时的第 ${min} 分自动备份` : `每隔 ${step} 小时的第 ${min} 分自动备份`
    }
    case 'custom':
    default:
      return state.customCron.trim() ? `自定义 Cron：${state.customCron.trim()}` : '请输入 5 段 Cron 表达式'
  }
}

/**
 * 按指定偏移秒数（Hub 服务器时区偏移）将 Unix 秒时间戳格式化为可读时刻：
 * 例如 "2026-12-09（周三）03:00"。
 *
 * 借助 UTC 字段偏移计算，彻底隔离浏览器本地时区的影响。
 */
export function formatUnixInOffset(unixSec: number, offsetSeconds: number): string {
  if (!Number.isFinite(unixSec) || unixSec <= 0) return '—'
  const shifted = new Date((unixSec + offsetSeconds) * 1000)
  const y = shifted.getUTCFullYear()
  const m = pad2(shifted.getUTCMonth() + 1)
  const d = pad2(shifted.getUTCDate())
  const hh = pad2(shifted.getUTCHours())
  const mm = pad2(shifted.getUTCMinutes())
  const wd = WEEKDAY_NAMES[shifted.getUTCDay()] ?? ''
  return `${y}-${m}-${d}（${wd}）${hh}:${mm}`
}
