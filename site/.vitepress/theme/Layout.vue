<script setup>
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Content, onContentUpdated, useData, useRouter } from 'vitepress'
import ink from '../../public/mark.svg?raw'

const mark = ink.replace(/fill="#\w+"/, 'fill="currentColor"').replace(/viewBox="[^"]+"/, 'viewBox="3 3 26 26"')

const { page, frontmatter, theme } = useData()
const router = useRouter()

const is = computed(() => (page.value.isNotFound ? 'nowhere' : frontmatter.value.layout === 'home' ? 'home' : 'page'))
const here = computed(() => '/' + page.value.relativePath.replace(/\.md$/, ''))
const groups = computed(() => [...theme.value.guides, theme.value.about])
const isHere = (item) => item.link === here.value || Boolean(item.holds && here.value.startsWith(item.holds))
const holdsHere = (group) => group.items.some(isHere)

const parts = computed(() => (is.value === 'page' ? (page.value.headers ?? []) : []))
const edit = computed(() => `${theme.value.github}/edit/main/docs/${page.value.relativePath}`)
const next = computed(() => {
  const all = theme.value.guides.flatMap((g) => g.items)
  const at = all.findIndex(isHere)
  return at < 0 ? undefined : all[at + 1]
})

// ---- the two lists: beside the page, or behind the pill at the foot of a small window -----------

const guides = ref()
const contents = ref()
const close = () => { for (const list of [guides.value, contents.value]) if (list?.matches(':popover-open')) list.hidePopover() }

// The group of the page is open; which others are is the reader's, until the next page.
watch(here, () => nextTick(() => {
  close()
  for (const group of guides.value?.querySelectorAll('details') ?? []) if (group.querySelector('[aria-current]')) group.open = true
}))

// ---- the part being read -------------------------------------------------------------------------

const reading = ref('')
let asked = 0
function read() {
  asked = 0
  let last = ''
  for (const part of parts.value) {
    const at = document.getElementById(part.slug)?.getBoundingClientRect().top
    if (at !== undefined && at < 140) last = part.slug
  }
  // The last part may be too short to reach the top.
  if (parts.value.length && scrollY > 0 && scrollY + innerHeight >= document.documentElement.scrollHeight - 2) last = parts.value.at(-1).slug
  reading.value = last
}
const scrolled = () => { asked ||= requestAnimationFrame(read) }
onContentUpdated(() => { if (typeof window !== 'undefined') scrolled() })

// ---- search --------------------------------------------------------------------------------------

const loadSearch = () => import('./Search.vue')
const Search = defineAsyncComponent(loadSearch)
const searching = ref(false)
function key(e) {
  const typing = e.target instanceof Element && e.target.closest('input, textarea, select, [contenteditable]')
  if ((e.key.toLowerCase() === 'k' && (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey) || (e.key === '/' && !typing && !e.metaKey && !e.ctrlKey && !e.altKey)) {
    e.preventDefault()
    searching.value = true
  }
}

// ---- a line of the first page becomes the title of the page it leads to --------------------------

const line = (path) => document.querySelector(`.home a[href="${path}"]`)
let shown
let left = ''
router.onBeforeRouteChange = async (href) => {
  close()
  const to = new URL(href, location.href).pathname
  left = here.value
  const from = line(to)
  if (!document.startViewTransition || matchMedia('(prefers-reduced-motion: reduce)').matches || !(from || to === '/')) return
  if (from) from.style.viewTransitionName = 'title'
  await new Promise((taken) => document.startViewTransition(() => new Promise((done) => { shown = done; taken() })))
}
router.onAfterRouteChange = async () => {
  await nextTick()
  if (!shown) return
  const back = line(left)
  if (back) {
    back.style.viewTransitionName = 'title'
    setTimeout(() => (back.style.viewTransitionName = ''), 600)
  }
  shown()
  shown = undefined
}

onMounted(() => {
  addEventListener('keydown', key)
  addEventListener('scroll', scrolled, { passive: true })
  addEventListener('resize', scrolled, { passive: true })
  scrolled()
})
onBeforeUnmount(() => {
  removeEventListener('keydown', key)
  removeEventListener('scroll', scrolled)
  removeEventListener('resize', scrolled)
})

const main = ref()
</script>

<template>
  <a class="skip" href="#content" @click="main.focus()">Skip to the text</a>

  <header class="bar">
    <a class="brand" href="https://servera.build" aria-label="Servera home">
      <span class="mark" aria-hidden="true" v-html="mark" />
      <span class="word">Servera</span>
    </a>
    <a class="docs" href="/" :aria-current="is === 'home' ? 'page' : undefined">Docs</a>
    <a class="github" :href="theme.github">GitHub</a>
    <button class="find" type="button" aria-haspopup="dialog" @click="searching = true" @pointerenter="loadSearch">
      <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true"><circle cx="7" cy="7" r="4.6" /><path d="m10.5 10.5 3.2 3.2" /></svg>
      <span>Search</span>
    </button>
    <a class="install" href="/guides/installation">Install</a>
  </header>

  <main id="content" ref="main" tabindex="-1" :class="is">
    <template v-if="is === 'nowhere'">
      <h1>Nothing here but <a href="/">a way back.</a></h1>
    </template>
    <Content v-else :class="{ text: is === 'page' }" />
    <nav v-if="is === 'home'" class="all" aria-label="All guides">
      <section v-for="group in groups" :key="group.name">
        <h2>{{ group.name }}</h2>
        <ul>
          <li v-for="item in group.items" :key="item.link"><a :href="item.link">{{ item.name }}</a></li>
        </ul>
      </section>
    </nav>
    <footer v-if="is === 'page'">
      <a class="edit" :href="edit">Edit on GitHub</a>
      <a v-if="next" class="next" :href="next.link" rel="next">
        <span class="sr">Next: </span>{{ next.name }}
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 8h10M9 4l4 4-4 4" /></svg>
      </a>
    </footer>
  </main>

  <template v-if="is === 'page'">
    <nav id="guides" ref="guides" class="list guides" aria-label="Guides" popover>
      <details v-for="group in groups" :key="group.name" name="guides" :open="holdsHere(group)">
        <summary>{{ group.name }}</summary>
        <ul>
          <li v-for="item in group.items" :key="item.link">
            <a :href="item.link" :aria-current="isHere(item) ? 'page' : undefined">{{ item.name }}</a>
          </li>
        </ul>
      </details>
    </nav>
    <nav v-if="parts.length > 1" id="contents" ref="contents" class="list contents" aria-label="On this page" popover>
      <ul>
        <li v-for="part in parts" :key="part.slug">
          <a :href="part.link" :aria-current="part.slug === reading ? 'true' : undefined" @click="close">{{ part.title }}</a>
        </li>
      </ul>
    </nav>
    <div class="pill">
      <button type="button" popovertarget="guides">Guides</button>
      <button v-if="parts.length > 1" type="button" popovertarget="contents">On This Page</button>
    </div>
  </template>

  <Search v-if="searching" @close="searching = false" />
</template>
