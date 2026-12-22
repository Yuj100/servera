<script setup>
import { computed, nextTick, onMounted, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vitepress'
import MiniSearch from 'minisearch'
import index from '@localSearchIndex'

// On its way as soon as this is, which is when the button is pointed at.
const built = index.root()

const emit = defineEmits(['close'])
const router = useRouter()
const dialog = ref()
const words = ref('')
const at = ref(0)
const pages = shallowRef()

onMounted(async () => {
  dialog.value.showModal()
  // What the index was built with (VitePress's local search).
  pages.value = MiniSearch.loadJSON((await built).default, { fields: ['title', 'titles', 'text'], storeFields: ['title', 'titles'] })
})

const plain = (html) => new DOMParser().parseFromString(html, 'text/html').body.textContent
// The guides answer; a decision is the reason behind one, and is found by its name.
const weight = (id, _, { titles }) => (id.startsWith('/guides/') ? 3 : 1) * (titles.length ? 1 : 2)
// As it is typed; else forgiving a mistake; else any one of the words.
const ways = [{ combineWith: 'AND' }, { combineWith: 'AND', fuzzy: 0.34 }, { fuzzy: 0.2 }]

const found = computed(() => {
  const asked = words.value.trim()
  if (!pages.value || !asked) return []
  let hits = []
  for (const way of ways) if (!hits.length) hits = pages.value.search(asked, { prefix: true, boost: { title: 6, titles: 2 }, boostDocument: weight, ...way })
  const taken = new Map()
  const rows = []
  for (const hit of hits) {
    const [path] = hit.id.split('#')
    const top = hit.titles.length === 0
    const many = taken.get(path) ?? 0
    if (many > (path.startsWith('/guides/') ? 2 : 0)) continue
    taken.set(path, many + 1)
    const of = plain(hit.titles[0] ?? hit.title)
    const whole = top || !path.startsWith('/guides/')
    rows.push({ id: hit.id, link: whole ? path : hit.id, name: whole ? of : plain(hit.title), of: whole ? '' : of })
    if (rows.length === 8) break
  }
  return rows
})
watch(found, () => (at.value = 0))

function key(e) {
  if (e.isComposing) return
  const step = { ArrowDown: 1, ArrowUp: -1 }[e.key]
  if (step && found.value.length) {
    e.preventDefault()
    at.value = (at.value + step + found.value.length) % found.value.length
    nextTick(() => document.getElementById(`found-${at.value}`)?.scrollIntoView({ block: 'nearest' }))
  } else if (e.key === 'Enter' && found.value[at.value]) {
    e.preventDefault()
    const { link } = found.value[at.value]
    if (e.metaKey || e.ctrlKey) return void open(link, '_blank', 'noopener')
    dialog.value.close()
    router.go(link)
  }
}
</script>

<template>
  <dialog ref="dialog" class="search" aria-label="Search" @close="emit('close')" @click.self="dialog.close()">
    <label>
      <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" aria-hidden="true"><circle cx="7" cy="7" r="4.6" /><path d="m10.5 10.5 3.2 3.2" /></svg>
      <input v-model="words" type="text" inputmode="search" enterkeyhint="go" placeholder="Search" aria-label="Search the documentation" autofocus autocomplete="off" autocorrect="off" autocapitalize="off" spellcheck="false" role="combobox" :aria-expanded="found.length > 0" aria-controls="found" :aria-activedescendant="found.length ? `found-${at}` : undefined" @keydown="key">
    </label>
    <ul v-if="found.length" id="found" role="listbox" aria-label="Pages">
      <li v-for="(row, i) in found" :key="row.id" role="presentation">
        <a :id="`found-${i}`" :href="row.link" role="option" tabindex="-1" :aria-selected="i === at" @pointermove="at = i" @click="dialog.close()">
          <span>{{ row.name }}</span><span v-if="row.of">{{ row.of }}</span>
        </a>
      </li>
    </ul>
    <p v-else-if="pages && words.trim()" role="status">Nothing for “{{ words.trim() }}”</p>
  </dialog>
</template>
