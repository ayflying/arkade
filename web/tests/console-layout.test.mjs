import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import assert from 'node:assert/strict'

const source = path => readFileSync(new URL(`../src/${path}`, import.meta.url), 'utf8')

for (const view of ['StackCreateView', 'k8s/K8sStackCreateView']) {
  test(`${view}：返回在标题区，部署只在表单末尾`, () => {
    const page = source(`views/${view}.vue`)
    const header = page.match(/<page-header[\s\S]*?<\/page-header>/)?.[0] ?? ''
    assert.match(header, /返回列表/)
    assert.doesNotMatch(header, /handleSubmit/)
    assert.match(page, /<stack-create-form[\s\S]*?#footer[\s\S]*?创建并部署[\s\S]*?<\/stack-create-form>/)
  })
}

test('配置编辑区之后渲染提交栏', () => {
  const form = source('components/stack/StackCreateForm.vue')
  assert.match(form, /<\/stack-file-editor>[\s\S]*?name="after-editor"[\s\S]*?name="footer"/)
})
