/**
 * Docker Compose profiles 前端辅助工具。
 *
 * 与后端 compose/profiles.go 保持同一套校验与 .env（COMPOSE_PROFILES）同步规则：
 * - 从 compose.yml 中提取服务声明的 profiles（支持行内数组与多行列表）；
 * - 从 .env 读取或更新 COMPOSE_PROFILES，只改该行、保留其他所有变量与注释。
 */

const PROFILE_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/
const COMPOSE_PROFILES_LINE_RE = /^(\s*(?:export\s+)?)COMPOSE_PROFILES(\s*=)(.*)$/

export function validateProfileName(name: string): boolean {
  return PROFILE_NAME_RE.test(name.trim())
}

export function normalizeProfiles(list: string[]): string[] {
  const seen = new Set<string>()
  for (const raw of list) {
    const s = raw.trim()
    if (s !== '' && PROFILE_NAME_RE.test(s)) {
      seen.add(s)
    }
  }
  return Array.from(seen).sort()
}

function stripInlineComment(line: string): string {
  let quote: '"' | "'" | null = null
  for (let i = 0; i < line.length; i++) {
    const ch = line[i]
    if (quote !== null) {
      if (ch === '\\' && quote === '"') {
        i++
        continue
      }
      if (ch === quote) quote = null
      continue
    }
    if (ch === '"' || ch === "'") {
      quote = ch
      continue
    }
    if (ch === '#' && (i === 0 || /\s/.test(line[i - 1] ?? ''))) {
      return line.slice(0, i)
    }
  }
  return line
}

function indentWidth(line: string): number {
  let w = 0
  for (let i = 0; i < line.length; i++) {
    if (line[i] === ' ') w++
    else if (line[i] === '\t') w += 2
    else break
  }
  return w
}

function unquoteYamlScalar(raw: string): string {
  const s = raw.trim()
  if ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'"))) {
    return s.slice(1, -1).trim()
  }
  return s
}

/**
 * 从 compose.yml 文本解析所有服务声明的 profiles（去重、升序）。
 * 仅用于界面一键候选展示，不替代后端 YAML 校验。
 */
export function parseComposeProfiles(yamlText: string): string[] {
  const lines = yamlText.replace(/\r\n/g, '\n').split('\n')
  const found = new Set<string>()

  let inServices = false
  let serviceIndent = -1
  let inProfilesBlock = false
  let profilesIndent = -1

  for (const rawLine of lines) {
    const clean = stripInlineComment(rawLine)
    const trimmed = clean.trim()
    if (trimmed === '') continue

    const indent = indentWidth(clean)

    if (!inServices) {
      if (indent === 0 && /^services\s*:\s*$/.test(trimmed)) {
        inServices = true
      }
      continue
    }

    if (indent === 0) {
      break
    }

    if (serviceIndent < 0) {
      serviceIndent = indent
    }

    if (inProfilesBlock) {
      if (indent > profilesIndent && trimmed.startsWith('-')) {
        const val = unquoteYamlScalar(trimmed.slice(1))
        if (val !== '') found.add(val)
        continue
      }
      inProfilesBlock = false
      profilesIndent = -1
    }

    if (indent <= serviceIndent) {
      continue
    }

    const match = trimmed.match(/^profiles\s*:\s*(.*)$/)
    if (!match) continue

    const rest = (match[1] ?? '').trim()
    if (rest === '') {
      inProfilesBlock = true
      profilesIndent = indent
      continue
    }

    if (rest.startsWith('[') && rest.endsWith(']')) {
      const inner = rest.slice(1, -1)
      for (const part of inner.split(',')) {
        const val = unquoteYamlScalar(part)
        if (val !== '') found.add(val)
      }
      continue
    }

    const single = unquoteYamlScalar(rest)
    if (single !== '') found.add(single)
  }

  return Array.from(found).sort()
}

/** 从 .env 读取 COMPOSE_PROFILES（去重、升序）。 */
export function readActiveProfilesFromEnv(envContent: string): string[] {
  const lines = envContent.replace(/\r\n/g, '\n').split('\n')
  let rawValue = ''
  for (const line of lines) {
    const m = line.match(COMPOSE_PROFILES_LINE_RE)
    if (!m) continue
    const valPart = stripInlineComment(m[3] ?? '').trim()
    rawValue = unquoteYamlScalar(valPart)
  }
  if (rawValue === '') return []
  const seen = new Set<string>()
  for (const part of rawValue.split(',')) {
    const s = part.trim()
    if (s !== '') seen.add(s)
  }
  return Array.from(seen).sort()
}

/**
 * 将选中的 profiles 同步写回 .env 的 COMPOSE_PROFILES；
 * 传入空数组时移除 COMPOSE_PROFILES 行，其他变量与注释原样保留。
 */
export function applyProfilesToEnv(envContent: string, profiles: string[]): string {
  const normalized = normalizeProfiles(profiles)
  const eol = envContent.includes('\r\n') ? '\r\n' : '\n'
  const hadTrailingNewline = envContent.endsWith('\n')
  const lines = envContent === '' ? [] : envContent.replace(/\r\n/g, '\n').split('\n')
  if (hadTrailingNewline && lines.length > 0 && lines[lines.length - 1] === '') {
    lines.pop()
  }

  let replaced = false
  const nextLines: string[] = []
  for (const line of lines) {
    const m = line.match(COMPOSE_PROFILES_LINE_RE)
    if (!m) {
      nextLines.push(line)
      continue
    }
    if (normalized.length === 0) {
      // 删除 COMPOSE_PROFILES 行
      continue
    }
    if (!replaced) {
      nextLines.push(`${m[1]}COMPOSE_PROFILES=${normalized.join(',')}`)
      replaced = true
    }
  }

  if (normalized.length > 0 && !replaced) {
    nextLines.push(`COMPOSE_PROFILES=${normalized.join(',')}`)
  }

  if (nextLines.length === 0) return ''
  return nextLines.join(eol) + (hadTrailingNewline || envContent === '' ? eol : '')
}
