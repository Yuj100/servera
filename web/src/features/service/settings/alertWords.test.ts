import { describe, expect, it } from 'vitest'
import type { Monitor } from '@/lib/types'
import { alertSpan, alertText, givenName, METRICS, metricText } from './alertWords'

const m = (metric: string, threshold: number, comparison: Monitor['comparison'] = 'above') => ({ metric, threshold, comparison })

describe('an alert', () => {
  it('says what it watches for', () => {
    expect(alertText(m('cpu_percent', 80))).toBe('CPU above 80%')
    expect(alertText(m('memory_percent', 90))).toBe('Memory above 90%')
    expect(alertText(m('memory_mb', 512))).toBe('Memory above 512 MB')
    expect(alertText(m('http_error_rate', 0.5))).toBe('Failed requests above 0.5%')
    expect(alertText(m('http_p95_ms', 1000))).toBe('Response time above 1000 ms')
    expect(alertText(m('restarts', 2))).toBe('More than 2 restarts')
    expect(alertText(m('http_requests', 1, 'below'))).toBe('Fewer than 1 request a minute')
  })

  it('says for how long, or within which time', () => {
    expect(alertSpan({ metric: 'cpu_percent', durationMinutes: 5 })).toBe('for 5 min')
    expect(alertSpan({ metric: 'restarts', durationMinutes: 90 })).toBe('in 1 hr 30 min')
  })

  it('has a name only when someone gave it one', () => {
    expect(givenName({ ...m('cpu_percent', 80), name: 'CPU above 80%' })).toBeUndefined()
    expect(givenName({ ...m('cpu_percent', 80), name: 'cpu_percent above 80' })).toBeUndefined()
    // Changed since, by a version that kept the old name.
    expect(givenName({ ...m('cpu_percent', 90), name: 'cpu_percent above 80' })).toBeUndefined()
    expect(givenName({ ...m('http_p95_ms', 800), name: 'Checkout is slow' })).toBe('Checkout is slow')
  })

  it('writes what was measured with its unit', () => {
    expect(metricText('cpu_percent', 93.21)).toBe('93%')
    expect(metricText('memory_mb', 1536)).toBe('1.5 GB')
    expect(metricText('restarts', 1)).toBe('1 restart')
    expect(metricText('http_p95_ms', 1290)).toBe('1.3 s')
    expect(metricText('http_requests', 0)).toBe('0 a minute')
  })

  it('has words for all it offers', () => {
    for (const metric of Object.keys(METRICS)) {
      expect(alertText(m(metric, 3))).not.toContain('_')
      expect(metricText(metric, 3)).not.toBe('3')
    }
  })
})
