import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  applyProfilesToEnv,
  parseComposeProfiles,
  readActiveProfilesFromEnv,
  validateProfileName
} from '../src/utils/stackProfiles.ts'

test('解析 compose.yml 中的行内数组与多行列表 profiles', () => {
  const yaml = `services:
  trainer:
    image: pytorch/pytorch
    profiles: ["train", "gpu"]
  infer:
    image: vllm/vllm-openai
    profiles:
      - infer
  redis:
    image: redis:7
`
  assert.deepEqual(parseComposeProfiles(yaml), ['gpu', 'infer', 'train'])
})

test('启用与清空 profiles 时同步更新 .env 中的 COMPOSE_PROFILES 并保留其余配置', () => {
  const base = '# db config\nDB_PASS=secret\n'
  const withProfiles = applyProfilesToEnv(base, ['train', 'gpu', 'train'])
  assert.ok(withProfiles.includes('# db config'))
  assert.ok(withProfiles.includes('DB_PASS=secret'))
  assert.deepEqual(readActiveProfilesFromEnv(withProfiles), ['gpu', 'train'])

  const cleared = applyProfilesToEnv(withProfiles, [])
  assert.deepEqual(readActiveProfilesFromEnv(cleared), [])
  assert.ok(cleared.includes('DB_PASS=secret'))
})

test('拒绝以连字符开头或含空格的非法 profile 名', () => {
  assert.equal(validateProfileName('train'), true)
  assert.equal(validateProfileName('gpu_v2.1'), true)
  assert.equal(validateProfileName('-evil'), false)
  assert.equal(validateProfileName('bad name'), false)
})
