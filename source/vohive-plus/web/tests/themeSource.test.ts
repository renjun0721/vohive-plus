import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'
const source=(p:string)=>readFileSync(new URL('../src/'+p,import.meta.url),'utf8')
test('next console preserves classic pages while providing light/dark navigation',()=>{
 const css=source('styles/next-console.css');assert.match(css,/html.dark/);assert.match(css,/--next-bg:#f3f4f9/);assert.match(css,/--next-bg:#11131e/);assert.match(css,/safe-area-inset-bottom/)
 const shell=source('layouts/AuthenticatedShell.vue');assert.match(shell,/aria-label="主导航"/);assert.match(shell,/aria-label="系统设置分类"/);assert.match(shell,/ErrorBoundary/)
 assert.match(source('main.ts'),/styles\/next-console.css/)
})
