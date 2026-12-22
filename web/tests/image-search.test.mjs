/**
 * 本地镜像搜索过滤单测与页面契约测试
 *
 * 直接运行：`node tests/image-search.test.mjs`
 */
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { filterImages } from '../src/utils/imageFilter.ts'

const here = dirname(fileURLToPath(import.meta.url))
const webRoot = resolve(here, '..')
const read = (rel) => readFileSync(resolve(webRoot, rel), 'utf8')

const sampleImages = [
  {
    id: 'sha256:0789306de2d1aaaa1111',
    tags: [],
    repositories: ['ghcr.io/acme/worker'],
    container_names: [],
    size: 120 * 1024 * 1024,
    created: 1700000000,
    containers: 0
  },
  {
    id: 'sha256:8ad55053005fbbbb2222',
    tags: ['nginx:1.27-alpine', 'registry.local/web/nginx:prod'],
    repositories: [],
    container_names: ['edge-gateway', 'docs-proxy'],
    size: 42 * 1024 * 1024,
    created: 1700000100,
    containers: 2
  },
  {
    id: 'sha256:08bdc2ba0c08cccc3333',
    tags: [],
    repositories: [],
    container_names: null,
    size: 80 * 1024 * 1024,
    created: 1700000200,
    containers: 0
  }
]

test('空或纯空白关键词返回全部镜像，且不修改原数组', () => {
  const res = filterImages(sampleImages, '   ')
  assert.equal(res.length, 3)
  assert.notEqual(res, sampleImages)
})

test('按标签、仓库名、镜像 ID（含短 ID）、引用容器名大小写不敏感检索', () => {
  assert.deepEqual(
    filterImages(sampleImages, 'NGINX:1.27').map((i) => i.id),
    ['sha256:8ad55053005fbbbb2222']
  )
  assert.deepEqual(
    filterImages(sampleImages, 'acme/worker').map((i) => i.id),
    ['sha256:0789306de2d1aaaa1111']
  )
  assert.deepEqual(
    filterImages(sampleImages, '08BDC2BA0C08').map((i) => i.id),
    ['sha256:08bdc2ba0c08cccc3333']
  )
  assert.deepEqual(
    filterImages(sampleImages, 'edge-gateway').map((i) => i.id),
    ['sha256:8ad55053005fbbbb2222']
  )
})

test('无标签镜像支持通过「无标签」或 <none> 检索', () => {
  assert.deepEqual(
    filterImages(sampleImages, '无标签').map((i) => i.id),
    ['sha256:0789306de2d1aaaa1111', 'sha256:08bdc2ba0c08cccc3333']
  )
  assert.deepEqual(
    filterImages(sampleImages, '<NONE>').map((i) => i.id),
    ['sha256:0789306de2d1aaaa1111', 'sha256:08bdc2ba0c08cccc3333']
  )
})

test('本地镜像页已接入搜索输入、过滤分页、切服重置与空结果清空入口', () => {
  const imageView = read('src/views/ImageListView.vue')
  const resourcePage = read('src/components/resource/ResourcePage.vue')

  assert.match(imageView, /filterImages\(items\.value,\s*keyword\.value\)/)
  assert.match(imageView, /slicePage\(filteredItems\.value,\s*page\.value\)/)
  assert.match(imageView, /:item-count="filteredItems\.length"/)
  assert.match(imageView, /watch\(keyword,\s*\(\)\s*=>\s*\{\s*page\.value = 1\s*\}\)/)
  assert.match(imageView, /keyword\.value = ''/)
  assert.match(imageView, /placeholder="搜索镜像名称 \/ 标签 \/ ID \/ 引用容器"/)
  assert.match(imageView, /没有匹配「\$\{keyword\.value\.trim\(\)\}」的镜像/)
  assert.match(imageView, /清空搜索/)
  assert.match(resourcePage, /<slot name="toolbar" \/>/)
  assert.match(resourcePage, /<slot name="empty-extra">/)
})
