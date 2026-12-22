import { MARK_SPINE } from '@/app/mark'
import { ARRIVAL, lightAlong, lightReach, MARK_MIDDLE, MARK_RADIUS, onRoad, roadView, smooth, type Box, type View } from './markRoad'

/** Pixels between two dots. */
const GAP = 8

interface Picture {
  view: View
  light: { x: number; y: number; reach: number }
  /** How much of the light, and of the dots it does not reach, has come on. */
  lit: number
  rest: number
  /** From a field of dots (0) to a mark cast solid (1). */
  solid: number
  opacity: number
  /** What the dots keep away from, and how strictly. */
  clear: Box
  clearing: number
}

// One dot per vertex: the shader measures how far it stands from the road and from the light, which gives
// its size. So a frame costs the page nothing but a few numbers.
const VERTEX = `
attribute vec2 at;
uniform vec2 size;
uniform float ratio, lit, rest, solid, opacity, clearing;
uniform vec3 view, light, spine[${MARK_SPINE.length}];
uniform vec4 clear;
varying float side, point, tone;
void main() {
  vec2 p = (at - view.xy) / view.z;
  float road = 1e3;
  for (int i = 0; i < ${MARK_SPINE.length - 1}; i++) {
    vec3 a = spine[i], b = spine[i + 1];
    vec2 ab = b.xy - a.xy, ap = p - a.xy;
    float t = clamp(dot(ap, ab) / dot(ab, ab), 0., 1.);
    road = min(road, distance(ap, ab * t) - mix(a.z, b.z, t));
  }
  road *= view.z;
  float edge = (${MARK_RADIUS} - length(p)) * view.z;
  float soft = light.z / 300.;
  vec2 v = (at - light.xy) / light.z;
  float l = exp(-dot(v, v)) * lit;
  float dots = rest * (.034 * min(1., .28 + l) + .05 * min(1., .35 + l) * exp(-road / 40.))
    + l * (.62 * exp(-road / (110. * soft)) + .12 * exp(-road / (420. * soft)));
  vec2 out_ = max(max(clear.xy - at, at - clear.zw), 0.);
  dots = min(dots, .62) * mix(1., smoothstep(20., 110., length(out_)), clearing);
  float t = mix(dots, 1., solid) * smoothstep(-1., 8., road) * smoothstep(0., 14., edge);
  side = ${GAP}. * sqrt(t) * ratio;
  tone = opacity * (.6 + .4 * min(1., t * 3.));
  point = ceil(side) + 2.;
  // A dot of no size would still be drawn as a pixel: it goes out of the picture.
  gl_Position = t < .0004 ? vec4(2., 2., 2., 1.) : vec4(at / size * vec2(2., -2.) + vec2(-1., 1.), 0., 1.);
  gl_PointSize = point;
}`

// A square with soft edges, so that a dot grows by less than a pixel at a time.
const FRAGMENT = `
precision mediump float;
uniform vec3 ink;
varying float side, point, tone;
void main() {
  vec2 c = clamp(side * .5 + .5 - abs(gl_PointCoord - .5) * point, 0., 1.);
  float a = c.x * c.y * tone;
  gl_FragColor = vec4(ink * a, a);
}`

const CONTEXT: WebGLContextAttributes = { antialias: false, depth: false, stencil: false, powerPreference: 'low-power' }

/** Draws the field on a canvas. */
function createPen(gl: WebGLRenderingContext, canvas: HTMLCanvasElement) {
  const program = gl.createProgram()
  for (const [type, source] of [[gl.VERTEX_SHADER, VERTEX], [gl.FRAGMENT_SHADER, FRAGMENT]] as const) {
    const shader = gl.createShader(type)!
    gl.shaderSource(shader, source)
    gl.compileShader(shader)
    gl.attachShader(program, shader)
  }
  gl.linkProgram(program)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(program) ?? 'WebGL')
  gl.useProgram(program)
  gl.enable(gl.BLEND)
  gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
  gl.clearColor(0, 0, 0, 0)
  gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer())
  const at = gl.getAttribLocation(program, 'at')
  gl.enableVertexAttribArray(at)
  gl.vertexAttribPointer(at, 2, gl.FLOAT, false, 0, 0)
  const names = ['size', 'ratio', 'lit', 'rest', 'solid', 'opacity', 'clearing', 'view', 'light', 'clear', 'ink', 'spine'] as const
  const slot = Object.fromEntries(names.map((n) => [n, gl.getUniformLocation(program, n)])) as Record<(typeof names)[number], WebGLUniformLocation | null>
  gl.uniform3fv(slot.spine, MARK_SPINE.flatMap(([x, y, half]) => [x - MARK_MIDDLE, y - MARK_MIDDLE, half]))
  let count = 0

  return {
    resize(width: number, height: number) {
      const ratio = Math.min(window.devicePixelRatio || 1, 2)
      canvas.width = Math.round(width * ratio)
      canvas.height = Math.round(height * ratio)
      canvas.style.width = `${width}px`
      canvas.style.height = `${height}px`
      gl.viewport(0, 0, canvas.width, canvas.height)
      gl.uniform2f(slot.size, width, height)
      gl.uniform1f(slot.ratio, ratio)
      const dots: number[] = []
      for (let y = GAP / 2; y < height + GAP; y += GAP) for (let x = GAP / 2; x < width + GAP; x += GAP) dots.push(x, y)
      gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(dots), gl.STATIC_DRAW)
      count = dots.length / 2
    },
    ink(rgb: number[]) {
      gl.uniform3f(slot.ink, rgb[0] / 255, rgb[1] / 255, rgb[2] / 255)
    },
    draw({ view, light, clear, ...p }: Picture) {
      gl.uniform3f(slot.view, view.x, view.y, view.unit)
      gl.uniform3f(slot.light, light.x, light.y, light.reach)
      gl.uniform4f(slot.clear, clear.left, clear.top, clear.right, clear.bottom)
      for (const n of ['lit', 'rest', 'solid', 'opacity', 'clearing'] as const) gl.uniform1f(slot[n], p[n])
      gl.clear(gl.COLOR_BUFFER_BIT)
      gl.drawArrays(gl.POINTS, 0, count)
    },
    end: () => gl.getExtension('WEBGL_lose_context')?.loseContext(),
  }
}

/** Without a graphics card the browser would draw every frame on the processor: then one still frame has to do. */
function getContext(canvas: HTMLCanvasElement) {
  const fast = canvas.getContext('webgl', { ...CONTEXT, failIfMajorPerformanceCaveat: true })
  return { fast: !!fast, gl: fast ?? canvas.getContext('webgl', CONTEXT) }
}

/** After this long without a hand on the page the light stands still. */
const PATIENCE = 120_000

/**
 * The picture of the entrance: the Servera mark as a field of dots, seen from its own road, with one light
 * that moves along it (docs/brand.md). It fills its host. It is still for reduced motion and without a
 * graphics card, stops while the tab is hidden, and is simply not there without WebGL.
 */
export class MarkPicture {
  readonly canvas = document.createElement('canvas')
  width = 0
  height = 0
  view: View = { x: 0, y: 0, unit: 1 }
  private readonly context = getContext(this.canvas)
  private pen = this.createPen()
  private readonly calm = window.matchMedia('(prefers-reduced-motion: reduce)')
  private readonly began = performance.now()
  private readonly ends: Array<() => void> = []
  private readonly sizes = new ResizeObserver(() => {
    this.resize()
    if (!this.moves) this.draw()
  })
  private readonly host: HTMLElement
  private around: Element | undefined
  private box: Box | undefined
  private frame = 0
  private drawn = 0
  private touched = performance.now()
  private last: Picture | undefined

  constructor(host: HTMLElement) {
    this.host = host
    this.canvas.setAttribute('aria-hidden', 'true')
    this.canvas.className = 'pointer-events-none absolute top-0 left-0'
    host.append(this.canvas)
    if (!this.pen) return
    this.sizes.observe(host)
    const theme = new MutationObserver(() => this.paint())
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
    const wake = () => {
      this.touched = performance.now()
      if (!this.frame) this.play()
    }
    const events = ['pointermove', 'pointerdown', 'keydown', 'focus'] as const
    for (const e of events) window.addEventListener(e, wake, { passive: true })
    this.calm.addEventListener('change', wake)
    // The graphics card can be taken away, by a crash or by sleep, and comes back only to who asks for it.
    this.canvas.addEventListener('webglcontextlost', (e) => e.preventDefault())
    this.canvas.addEventListener('webglcontextrestored', () => {
      this.pen = this.createPen()
      this.pen?.resize(this.width, this.height)
      this.paint()
    })
    this.ends.push(
      () => this.sizes.disconnect(),
      () => theme.disconnect(),
      () => events.forEach((e) => window.removeEventListener(e, wake)),
      () => this.calm.removeEventListener('change', wake),
    )
    this.resize()
    this.play()
  }

  /** Whether it can move at all, here and now. */
  get moves() {
    return !!this.pen && this.context.fast && !this.calm.matches && this.width > 0
  }

  /** The dots keep away from this element, wherever it goes and however it grows. */
  keepAwayFrom(el: Element | undefined) {
    if (this.around) this.sizes.unobserve(this.around)
    this.around = el
    if (el) this.sizes.observe(el)
  }

  /** Draws it as someone else says, from now on: the ordinary movement has ended. */
  direct(change: Partial<Picture>) {
    cancelAnimationFrame(this.frame)
    this.frame = -1
    if (this.last) this.pen?.draw({ ...this.last, ...change })
  }

  /** Takes the ordinary movement up again. */
  play() {
    if (!this.pen) return
    cancelAnimationFrame(this.frame)
    this.frame = 0
    this.draw()
    if (!this.moves) return
    const loop = (now: number) => {
      if (now - this.touched > PATIENCE) {
        this.frame = 0
        return
      }
      this.frame = requestAnimationFrame(loop)
      // As often as the screen while the light arrives, about 30 times a second after that.
      if (now - this.drawn > 30 || now - this.began < ARRIVAL * 1000) this.draw(now)
    }
    this.frame = requestAnimationFrame(loop)
  }

  end() {
    cancelAnimationFrame(this.frame)
    this.ends.forEach((f) => f())
    this.pen?.end()
    this.canvas.remove()
  }

  /** It is only an ornament: whatever is wrong with the graphics, the page over it works. */
  private createPen() {
    try {
      return this.context.gl ? createPen(this.context.gl, this.canvas) : undefined
    } catch {
      return undefined
    }
  }

  private resize() {
    const { clientWidth: width, clientHeight: height } = this.host
    // A phone's keyboard makes the window shorter; the picture stays where it was.
    const keyboard = width === this.width && height < this.height && document.activeElement instanceof HTMLInputElement && window.matchMedia('(pointer: coarse)').matches
    if (keyboard || !this.pen || (width === this.width && height === this.height)) return
    this.width = width
    this.height = height
    this.view = roadView(width, height)
    this.pen.resize(width, height)
    this.paint()
  }

  /** In the ink of the appearance the page has now. */
  private paint() {
    this.pen?.ink((getComputedStyle(this.host).color.match(/[\d.]+/g) ?? ['255', '255', '255']).map(Number))
    if (this.frame >= 0) this.draw()
  }

  private draw(now = performance.now()) {
    if (!this.pen || this.width === 0) return
    const seconds = this.moves ? (now - this.began) / 1000 : ARRIVAL
    const target = this.clearance()
    // Follows what it keeps away from, instead of jumping when an error adds a line.
    this.box = this.box && this.moves ? ease(this.box, target, Math.min(1, (now - this.drawn) / 120)) : target
    this.drawn = now
    this.last = {
      view: this.view,
      light: { ...onRoad(lightAlong(seconds, this.view, this.height), this.view), reach: lightReach(this.width, this.view) },
      lit: smooth(0, 0.9, seconds),
      rest: smooth(0.2, 1.6, seconds),
      solid: 0,
      opacity: 1,
      clear: this.box,
      clearing: 1,
    }
    this.pen.draw(this.last)
  }

  private clearance(): Box {
    if (this.around) {
      // A page that is gone leaves its place clear until the next one has stood there.
      if (!this.around.isConnected && this.box) return this.box
      const host = this.host.getBoundingClientRect()
      const r = this.around.getBoundingClientRect()
      return { left: r.left - host.left, top: r.top - host.top, right: r.right - host.left, bottom: r.bottom - host.top }
    }
    // Nobody said what stands on it: a column in the middle.
    const half = Math.min(240, this.width / 2 - 16)
    return { left: this.width / 2 - half, top: this.height * 0.14, right: this.width / 2 + half, bottom: this.height * 0.86 }
  }
}

const ease = (a: Box, b: Box, t: number): Box => ({
  left: a.left + (b.left - a.left) * t,
  top: a.top + (b.top - a.top) * t,
  right: a.right + (b.right - a.right) * t,
  bottom: a.bottom + (b.bottom - a.bottom) * t,
})
