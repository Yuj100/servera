import { describe, expect, it } from 'vitest'
import type { SignInProvider } from '@/lib/types'
import { complete, domainsOf, fieldsOf, issuerOf, presetOf, requestOf, savedAs, sharedTenant, whereOf } from './providers'

const saved = (p: Partial<SignInProvider>): SignInProvider => ({
  id: 'p1',
  kind: 'oidc',
  name: 'Company',
  hasSecret: true,
  hasSamlMetadata: false,
  allowedDomains: [],
  trustEmail: false,
  joinRole: 'member',
  groupMappings: [],
  groupsClaim: '',
  requireGroup: false,
  scim: false,
  createdAt: '2026-12-01T00:00:00Z',
  ...p,
})

describe('presetOf', () => {
  it.each([
    ['https://accounts.google.com', 'google'],
    ['https://accounts.google.com/', 'google'],
    ['https://login.microsoftonline.com/acme.example/v2.0', 'microsoft'],
    ['https://acme.okta.com', 'okta'],
    ['https://auth.acme.example/realms/staff', 'keycloak'],
    ['https://gitlab.com', 'oidc'],
    ['https://acme.okta.com/oauth2/default', 'oidc'],
  ] as const)('reads %s as %s', (issuer, preset) => {
    expect(presetOf(saved({ issuer }))).toBe(preset)
  })
  it('takes the other kinds as they are', () => {
    expect(presetOf(saved({ kind: 'saml' }))).toBe('saml')
    expect(presetOf(saved({ kind: 'github' }))).toBe('github')
  })
})

describe('issuerOf', () => {
  it('gives back the issuer a provider was saved with', () => {
    for (const issuer of ['https://accounts.google.com', 'https://login.microsoftonline.com/acme.example/v2.0', 'https://acme.okta.com', 'https://auth.acme.example/realms/staff', 'https://gitlab.com']) {
      const p = saved({ issuer })
      expect(issuerOf(presetOf(p), fieldsOf(presetOf(p), p))).toBe(issuer)
    }
  })
  it('takes addresses with or without a scheme and a slash', () => {
    const f = fieldsOf('okta')
    expect(issuerOf('okta', { ...f, okta: ' https://acme.okta.com/ ' })).toBe('https://acme.okta.com')
    expect(issuerOf('keycloak', { ...f, keycloak: 'auth.acme.example/', realm: 'staff' })).toBe('https://auth.acme.example/realms/staff')
    expect(issuerOf('keycloak', { ...f, keycloak: 'http://localhost:8080', realm: 'master' })).toBe('http://localhost:8080/realms/master')
  })
})

it('refuses a tenant that everyone is in', () => {
  expect(sharedTenant(' Common')).toBe(true)
  expect(sharedTenant('acme.example')).toBe(false)
})

it('reads domains however they are typed', () => {
  expect(domainsOf('@Acme.example, studio.example;acme.example\nlab.example ')).toEqual(['acme.example', 'studio.example', 'lab.example'])
  expect(domainsOf(' ')).toEqual([])
})

describe('requestOf', () => {
  it('asks for a new provider with nothing it does not need', () => {
    const f = { ...fieldsOf('google'), clientId: ' id ', secret: ' s ', join: 'w1' }
    expect(requestOf('google', f)).toEqual({
      kind: 'oidc',
      name: 'Google',
      issuer: 'https://accounts.google.com',
      clientId: 'id',
      clientSecret: 's',
      allowedDomains: [],
      trustEmail: false,
      // Nobody joins without a domain.
      joinWorkspaceId: undefined,
      joinRole: 'member',
      groupsClaim: undefined,
      groupMappings: [],
      requireGroup: false,
    })
  })
  it('trusts the addresses of a Microsoft tenant, and of another provider only when told', () => {
    expect(requestOf('microsoft', { ...fieldsOf('microsoft'), tenant: 'acme.example' }).trustEmail).toBe(true)
    expect(requestOf('oidc', { ...fieldsOf('oidc'), trust: true }).trustEmail).toBe(true)
    expect(requestOf('okta', { ...fieldsOf('okta'), trust: true }).trustEmail).toBe(false)
  })
  it('keeps the secret, the metadata and the groups of one that exists', () => {
    const groupMappings = [{ group: 'eng', workspaceId: 'w1', role: 'member' as const }]
    const p = saved({ issuer: 'https://acme.okta.com', clientId: 'c', groupMappings, requireGroup: true })
    expect(requestOf('okta', fieldsOf('okta', p), p)).toMatchObject({ clientSecret: undefined, groupMappings, requireGroup: true })
    const s = saved({ kind: 'saml', hasSamlMetadata: true })
    expect(requestOf('saml', fieldsOf('saml', s), s)).toMatchObject({ kind: 'saml', samlMetadata: undefined })
  })
  it('sends one form of the metadata', () => {
    const f = { ...fieldsOf('saml'), metadataUrl: 'https://idp.example/m', metadata: '<x/>' }
    expect(requestOf('saml', f)).toMatchObject({ samlMetadataUrl: 'https://idp.example/m' })
    expect(requestOf('saml', f)).not.toHaveProperty('samlMetadata')
    expect(requestOf('saml', { ...f, pasted: true })).toMatchObject({ samlMetadata: '<x/>' })
    expect(requestOf('saml', { ...f, pasted: true })).not.toHaveProperty('samlMetadataUrl')
  })
})

describe('complete', () => {
  const filled = { clientId: 'c', secret: 's' }
  it('waits for everything a new provider asks for', () => {
    expect(complete('google', { ...fieldsOf('google'), ...filled })).toBe(true)
    expect(complete('google', { ...fieldsOf('google'), ...filled, secret: ' ' })).toBe(false)
    expect(complete('google', { ...fieldsOf('google'), ...filled, name: '' })).toBe(false)
    expect(complete('keycloak', { ...fieldsOf('keycloak'), ...filled, keycloak: 'auth.acme.example' })).toBe(false)
    expect(complete('github', fieldsOf('github'))).toBe(true)
    // It has no name of its own.
    expect(complete('saml', { ...fieldsOf('saml'), metadataUrl: 'https://idp.example/m' })).toBe(false)
    expect(complete('saml', { ...fieldsOf('saml'), name: 'Company', pasted: true })).toBe(false)
  })
  it('lets one that exists keep its secret and its metadata', () => {
    const p = saved({ issuer: 'https://acme.okta.com', clientId: 'c' })
    expect(complete('okta', fieldsOf('okta', p), p)).toBe(true)
    expect(complete('okta', { ...fieldsOf('okta', p), okta: '' }, p)).toBe(false)
    const s = saved({ kind: 'saml', hasSecret: false, hasSamlMetadata: true })
    expect(complete('saml', fieldsOf('saml', s), s)).toBe(true)
  })
})

it('changes one thing of a saved provider', () => {
  const p = saved({ issuer: 'https://acme.okta.com', clientId: 'c', allowedDomains: ['acme.example'], joinWorkspaceId: 'w1' })
  expect(savedAs(p, { requireGroup: true })).toMatchObject({ kind: 'oidc', name: 'Company', clientId: 'c', allowedDomains: ['acme.example'], joinWorkspaceId: 'w1', requireGroup: true })
  expect(savedAs(p)).not.toHaveProperty('clientSecret')
})

it('says where a provider is', () => {
  expect(whereOf(saved({ issuer: 'https://acme.okta.com' }))).toBe('acme.okta.com')
  expect(whereOf(saved({ kind: 'saml', samlMetadataUrl: 'https://adfs.acme.example/metadata' }))).toBe('adfs.acme.example')
  expect(whereOf(saved({ kind: 'saml' }))).toBe('SAML, from pasted metadata')
})
