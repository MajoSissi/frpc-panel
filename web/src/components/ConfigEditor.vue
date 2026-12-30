<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { EditorView, basicSetup } from 'codemirror'
import { EditorState } from '@codemirror/state'
import { keymap } from '@codemirror/view'
import { defaultKeymap, historyKeymap, indentWithTab } from '@codemirror/commands'
import { searchKeymap } from '@codemirror/search'
import { StreamLanguage } from '@codemirror/language'
import { toml as tomlMode } from '@codemirror/legacy-modes/mode/toml'
import { yaml as yamlMode } from '@codemirror/legacy-modes/mode/yaml'
import { json as jsonMode } from '@codemirror/legacy-modes/mode/javascript'
import { properties as iniMode } from '@codemirror/legacy-modes/mode/properties'
import { oneDark } from '@codemirror/theme-one-dark'

const props = defineProps<{
  modelValue: string
  language: 'toml' | 'yaml' | 'json' | 'ini'
  readonly?: boolean
}>()
const emit = defineEmits<{
  (e: 'update:modelValue', v: string): void
  (e: 'save'): void
}>()

const host = ref<HTMLDivElement>()
let view: EditorView | null = null
let applying = false

function langExt(lang: string) {
  switch (lang) {
    case 'yaml':
      return StreamLanguage.define(yamlMode)
    case 'json':
      return StreamLanguage.define(jsonMode)
    case 'ini':
      return StreamLanguage.define(iniMode)
    default:
      return StreamLanguage.define(tomlMode)
  }
}

function create() {
  if (!host.value) return
  view = new EditorView({
    parent: host.value,
    state: EditorState.create({
      doc: props.modelValue,
      extensions: [
        basicSetup,
        oneDark,
        langExt(props.language),
        EditorView.editable.of(!props.readonly),
        keymap.of([
          indentWithTab,
          ...defaultKeymap,
          ...historyKeymap,
          ...searchKeymap,
          {
            key: 'Mod-s',
            preventDefault: true,
            run: () => {
              emit('save')
              return true
            },
          },
        ]),
        EditorView.updateListener.of((u) => {
          if (u.docChanged && !applying) emit('update:modelValue', u.state.doc.toString())
        }),
        EditorView.theme({
          '&': { height: '100%', fontSize: '13px' },
          '.cm-scroller': { fontFamily: 'var(--font-mono)', lineHeight: '1.6' },
          '.cm-gutters': { background: '#21252b', borderRight: '1px solid #3e4451', color: '#636d83' },
          '.cm-activeLine': { background: 'rgba(97,175,239,0.06)' },
          '.cm-activeLineGutter': { background: 'rgba(97,175,239,0.08)' },
          '.cm-content': { caretColor: '#a8c8ff' },
          '&.cm-focused': { outline: 'none' },
        }),
      ],
    }),
  })
}

onMounted(create)
onBeforeUnmount(() => {
  view?.destroy()
  view = null
})

watch(
  () => props.modelValue,
  (val) => {
    if (!view) return
    if (val !== view.state.doc.toString()) {
      applying = true
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: val },
      })
      applying = false
    }
  },
)

watch(
  () => props.language,
  () => {
    // 语言切换时重建编辑器
    view?.destroy()
    view = null
    create()
  },
)

function jumpToLine(line: number) {
  if (!view || !line) return
  const l = Math.min(Math.max(1, line), view.state.doc.lines)
  const pos = view.state.doc.line(l).from
  view.dispatch({ selection: { anchor: pos }, scrollIntoView: true })
  view.focus()
}

defineExpose({ jumpToLine })
</script>

<template>
  <div class="editor-wrap">
    <div ref="host" class="editor-host"></div>
  </div>
</template>

<style scoped>
.editor-wrap {
  height: 100%;
  overflow: hidden;
  border-radius: 0;
  border: 1px solid var(--od-border);
  background: #282c34;
}
.editor-host {
  height: 100%;
  overflow: hidden;
}
.editor-host :deep(.cm-editor) {
  height: 100%;
}
</style>
