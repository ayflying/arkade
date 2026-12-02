import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const root = resolve(import.meta.dirname, '..')
const read = (rel) => readFileSync(resolve(root, rel), 'utf8')

test('编排定时备份前端 API 与面板契约完整', () => {
  const types = read('src/types/stackBackup.ts')
  for (const token of ['StackBackupSchedule', 'cron_expr', 'include_volumes', 'next_run_at', 'last_status']) {
    assert.ok(types.includes(token), `stackBackup.ts 应包含 ${token}`)
  }

  const api = read('src/api/stackBackups.ts')
  for (const token of ['backup-schedule', 'getStackBackupSchedule', 'saveStackBackupSchedule', 'deleteStackBackupSchedule']) {
    assert.ok(api.includes(token), `stackBackups.ts 应包含 ${token}`)
  }

  const panel = read('src/components/stack/StackBackupsPanel.vue')
  assert.ok(panel.includes('StackBackupScheduleCard'))
  assert.ok(panel.includes('stack-backup-schedule-card'))
})
