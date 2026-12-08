import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc'
import {
  buildCronFromState,
  defaultScheduleFormState,
  describeScheduleState,
  formatUnixInOffset,
  parseCronToState
} from '../src/utils/backupScheduleCron.ts'

const root = resolve(import.meta.dirname, '..')
const read = (rel) => readFileSync(resolve(root, rel), 'utf8')

test('编排定时备份前端 API 与面板契约完整', () => {
  const types = read('src/types/stackBackup.ts')
  for (const token of [
    'StackBackupSchedule',
    'StackBackupSchedulePreview',
    'server_timezone',
    'server_offset_seconds',
    'upcoming_runs',
    'cron_expr',
    'include_volumes',
    'next_run_at',
    'last_status'
  ]) {
    assert.ok(types.includes(token), `stackBackup.ts 应包含 ${token}`)
  }

  const api = read('src/api/stackBackups.ts')
  for (const token of [
    'backup-schedule',
    'getStackBackupSchedule',
    'saveStackBackupSchedule',
    'deleteStackBackupSchedule',
    'previewStackBackupSchedule'
  ]) {
    assert.ok(api.includes(token), `stackBackups.ts 应包含 ${token}`)
  }

  const panel = read('src/components/stack/StackBackupsPanel.vue')
  assert.ok(panel.includes('StackBackupScheduleCard'))
  assert.ok(panel.includes('stack-backup-schedule-card'))

  // 编译 StackBackupScheduleCard.vue，确保可视化控件与预览绑定无误
  const filename = resolve(root, 'src/components/stack/StackBackupScheduleCard.vue')
  const { descriptor, errors } = parse(readFileSync(filename, 'utf8'), { filename })
  assert.deepEqual(errors, [])
  const script = compileScript(descriptor, { id: 'StackBackupScheduleCard.vue' })
  const template = compileTemplate({
    source: descriptor.template.content,
    filename,
    id: 'StackBackupScheduleCard.vue',
    compilerOptions: { bindingMetadata: script.bindings }
  })
  assert.deepEqual(template.errors, [])
})

test('定时备份可视化状态与 5 段 Cron 双向转换准确', () => {
  const daily = { ...defaultScheduleFormState(), mode: 'daily', hour: 3, minute: 15 }
  assert.equal(buildCronFromState(daily), '15 3 * * *')
  assert.equal(parseCronToState('15 3 * * *').mode, 'daily')
  assert.equal(describeScheduleState(daily), '每天 03:15 自动备份')

  const weekly = { ...defaultScheduleFormState(), mode: 'weekly', hour: 4, minute: 0, weekdays: [0, 1, 5] }
  assert.equal(buildCronFromState(weekly), '0 4 * * 1,5,0')
  const parsedWeekly = parseCronToState('0 4 * * 1,5,7')
  assert.equal(parsedWeekly.mode, 'weekly')
  assert.deepEqual(parsedWeekly.weekdays, [1, 5, 0])

  const monthly = { ...defaultScheduleFormState(), mode: 'monthly', monthDay: 15, hour: 2, minute: 30 }
  assert.equal(buildCronFromState(monthly), '30 2 15 * *')
  assert.equal(parseCronToState('30 2 15 * *').monthDay, 15)

  const interval = { ...defaultScheduleFormState(), mode: 'interval', intervalHours: 6, minute: 5 }
  assert.equal(buildCronFromState(interval), '5 */6 * * *')
  assert.equal(parseCronToState('5 */6 * * *').intervalHours, 6)
  assert.equal(parseCronToState('0 * * * *').intervalHours, 1)

  const complex = parseCronToState('*/15 9-18 * 1,6 1-5')
  assert.equal(complex.mode, 'custom')
  assert.equal(buildCronFromState(complex), '*/15 9-18 * 1,6 1-5')

  // 按 UTC+8（28800 秒）格式化 2026-12-08T19:00:00Z => 2026-12-09（周三）03:00
  const ts = Date.UTC(2026, 11, 8, 19, 0, 0) / 1000
  assert.equal(formatUnixInOffset(ts, 8 * 3600), '2026-12-09（周三）03:00')
})
