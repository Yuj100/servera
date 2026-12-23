import { describe, expect, it } from 'vitest'
import {
  checkAbsolute,
  checkAmount,
  checkCPU,
  checkDomain,
  checkHeaders,
  checkImage,
  checkInside,
  checkMemory,
  checkMountPath,
  checkRequestSize,
  checkRequestURL,
  checkStaticDir,
  checkUser,
  cpuText,
  memoryText,
  parseCPU,
  parseMemory,
  readAddress,
  wholeNumber,
} from './checks'

describe('what a field takes', () => {
  it('can be a fraction where an amount is asked', () => {
    expect(checkAmount(100)('0.5')).toBeUndefined()
    expect(checkAmount(100)('101')).toBe('Use a number up to 100.')
    expect(checkAmount()('1500')).toBeUndefined()
    for (const wrong of ['1.', '.', '1.2.3']) expect(checkAmount()(wrong)).toBe('Use a number.')
  })

  it('may always be left empty', () => {
    for (const check of [wholeNumber(1, 9), checkImage, checkUser, checkAbsolute, checkInside, checkStaticDir, checkMemory, checkCPU]) {
      expect(check('')).toBeUndefined()
    }
  })

  it('names the range of a number', () => {
    const port = wholeNumber(1, 65535)
    expect(port('3000')).toBeUndefined()
    for (const wrong of ['0', '65536', '30.5', '-1', '3e3', 'http']) expect(port(wrong)).toBe('Use a whole number from 1 to 65,535.')
  })

  it('takes a request as the server does', () => {
    for (const url of ['https://api.example.com/jobs', 'http://api.servera.internal:8080', '${{URL}}/jobs', 'https://a.dev/${{ KEY }}']) expect(checkRequestURL(url)).toBeUndefined()
    for (const wrong of ['', 'api.example.com', 'ftp://a.dev', 'https://', 'https://a.dev/a b', 'https://a.dev/a b/${{KEY}}']) expect(checkRequestURL(wrong)).toBeDefined()
    expect(checkHeaders([])).toBeUndefined()
    expect(checkHeaders(['Authorization: Bearer ${{TOKEN}}', 'X-Key:1'])).toBeUndefined()
    expect(checkHeaders(['X-Key: 1', 'Bearer abc'])).toBe('Write “Bearer abc” as Name: value.')
    expect(checkHeaders(['X-Key:'])).toBeDefined()
    expect(checkHeaders(['a'.repeat(900)])!.length).toBeLessThan(80)
    expect(checkRequestSize({ url: 'https://a.dev', body: 'x'.repeat(60_000) })).toBeUndefined()
    // Bytes, not letters.
    expect(checkRequestSize({ url: 'https://a.dev', headers: ['X-Key: 1'], body: 'ü'.repeat(33_000) })).toBeDefined()
  })

  it('refuses what the server would refuse', () => {
    for (const image of ['nginx', `ghcr.io/acme/api:1.2@sha256:${'ab12'.repeat(16)}`, 'localhost:5000/api', 'https://hub.docker.com/_/nginx', 'docker pull acme/api:2']) expect(checkImage(image)).toBeUndefined()
    for (const wrong of ['docker run nginx', 'UPPER', 'https://x.y/z', 'a b']) expect(checkImage(wrong)).toBeDefined()
    expect(checkUser('1000:1000')).toBeUndefined()
    expect(checkUser('node')).toBeUndefined()
    expect(checkUser('a b')).toBeDefined()
    expect(checkAbsolute('app')).toBeDefined()
    expect(checkInside('/apps/api')).toBeUndefined()
    expect(checkInside('../secrets')).toBeDefined()
    expect(checkStaticDir('dist/web')).toBeUndefined()
    expect(checkStaticDir('/dist')).toBeDefined()
    expect(checkStaticDir('my site')).toBeDefined()
    expect(checkMountPath('/data')).toBeUndefined()
    for (const wrong of ['', 'data', '/', '/a/../b']) expect(checkMountPath(wrong)).toBeDefined()
  })
})

describe('a size', () => {
  it('is read the ways people write it', () => {
    expect(parseMemory('512')).toBe(512)
    expect(parseMemory('512mb')).toBe(512)
    expect(parseMemory('1.5 GB')).toBe(1536)
    expect(parseMemory('1,5g')).toBe(1536)
    expect(parseMemory('2')).toBe(2048)
    expect(parseMemory('lots')).toBeUndefined()
    expect(parseCPU('0.5')).toBe(0.5)
    expect(parseCPU('.25')).toBe(0.25)
    expect(parseCPU('2 vCPU')).toBe(2)
    expect(parseCPU('500m')).toBe(0.5)
    expect(parseCPU('all')).toBeUndefined()
  })

  it('is written as it is set, never rounded', () => {
    expect(memoryText(512)).toBe('512 MB')
    expect(memoryText(1536)).toBe('1.5 GB')
    expect(memoryText(1280)).toBe('1.25 GB')
    expect(memoryText(1300)).toBe('1300 MB')
    expect(cpuText(1.25)).toBe('1.25 vCPU')
    for (const mb of [128, 1024, 1300, 1536, 65536]) expect(parseMemory(memoryText(mb))).toBe(mb)
  })

  it('has a floor', () => {
    expect(checkMemory('8 MB')).toBeDefined()
    expect(checkMemory('32 MB')).toBeUndefined()
    expect(checkCPU('0.01')).toBeDefined()
    expect(checkCPU('0.1')).toBeUndefined()
  })
})

const hostOf = (text: string) => readAddress(text).hostname

describe('a domain', () => {
  it('is taken out of an address that was pasted', () => {
    expect(hostOf(' https://Shop.Acme.dev/cart?x=1 ')).toBe('shop.acme.dev')
    expect(hostOf('shop.acme.dev:8443')).toBe('shop.acme.dev')
    expect(hostOf('shop.acme.dev.')).toBe('shop.acme.dev')
    expect(hostOf('*.stores.acme.dev')).toBe('*.stores.acme.dev')
  })
  it('may be written with any letters, as DNS has them', () => {
    expect(hostOf('Müller.example')).toBe('xn--mller-kva.example')
    expect(checkDomain(hostOf('*.bücher.example'))).toBeUndefined()
    expect(checkDomain(hostOf('mü ller.example'))).toBeDefined()
  })
  it('may come with its port', () => {
    expect(['shop.acme.dev:8080', 'http://shop.acme.dev:8080/cart', 'shop.acme.dev', 'shop.acme.dev:x'].map((t) => readAddress(t).port)).toEqual(['8080', '8080', undefined, undefined])
  })
  it('has at least two parts', () => {
    for (const ok of ['', 'acme.dev', 'a.b.c.acme.dev', '*.acme.dev', 'xn--mller-kva.example']) expect(checkDomain(ok)).toBeUndefined()
    for (const wrong of ['acme', 'shop acme.dev', '-a.dev', 'a.*.dev', 'acme.d']) expect(checkDomain(wrong)).toBeDefined()
  })
})
