import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Unread } from '@/components/Unread'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Switch } from '@/components/ui/Input'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { keys, useTCPProxies } from '@/lib/queries'
import type { TCPProxy } from '@/lib/types'
import { AddressRow, SettingRow } from './fields'
import { useSettings } from './useSettings'

/** Whether a database is reached from outside: a port of its own on the internet, and what it asks of clients. */
export function PublicAccess() {
  const { ctx, canEdit } = useSettings()
  const { service } = ctx.node
  const env = ctx.environment.id
  const qc = useQueryClient()
  const proxies = useTCPProxies(service.id, env)
  const [closing, setClosing] = useState(false)
  const list = keys.tcpProxies(service.id, env)
  // Its public address is in the variables too.
  const refresh = () => void qc.invalidateQueries({ queryKey: keys.serviceScoped(service.id, env) })
  const open = useMutation({
    mutationFn: () => api.createTCPProxy(service.id, env),
    meta: { silent: true },
    onSuccess: (p) => {
      qc.setQueryData<TCPProxy[]>(list, [p])
      refresh()
    },
  })
  const close = useMutation({
    mutationFn: (p: TCPProxy) => api.deleteTCPProxy(p.id),
    onSuccess: () => {
      setClosing(false)
      qc.setQueryData<TCPProxy[]>(list, [])
      refresh()
    },
  })
  const tls = useMutation({
    mutationFn: (v: { p: TCPProxy; on: boolean }) => api.updateTCPProxy(v.p.id, { requireTls: v.on }),
    meta: { silent: true },
    onSuccess: (p) => {
      qc.setQueryData<TCPProxy[]>(list, (l) => l?.map((x) => (x.id === p.id ? p : x)))
      refresh()
    },
  })
  const proxy = proxies.data?.[0]
  const on = open.isPending || !!proxy
  const required = tls.isPending ? tls.variables.on : proxy?.requireTls
  if (proxies.isError) return <Unread title="Public access" error={proxies.error} onRetry={proxies.refetch} />
  return (
    <>
      <SettingRow
        id="public"
        title="Public access"
        hint="A port of its own on the internet, for clients outside Servera. The variables get its address too."
        problem={open.error ? errorMessage(open.error) : undefined}
        value={!canEdit && proxies.data ? (on ? 'On' : 'Off') : undefined}
      >
        {proxies.isPending ? (
          <Skeleton className="h-3 w-8 animate-appear" />
        ) : (
          canEdit && <Switch label="Public access" checked={on} disabled={open.isPending} onChange={(next) => (next ? open.mutate() : setClosing(true))} />
        )}
      </SettingRow>
      {proxy && (
        <div className="animate-fade-in">
          <AddressRow id="public-address" title="Public address" address={`${proxy.domain}:${proxy.publicPort}`} />
        </div>
      )}
      {proxy?.protocol && (
        <div className="animate-fade-in">
          <SettingRow
            id="require-tls"
            title="Require TLS"
            hint={`Clients have to encrypt their connection, with a certificate for ${proxy.domain} that they can verify.`}
            note={required ? undefined : 'Without it, a client can send its password and data in plain text.'}
            tone="warning"
            problem={tls.error ? errorMessage(tls.error) : undefined}
            value={canEdit ? undefined : required ? 'On' : 'Off'}
          >
            {canEdit && <Switch label="Require TLS" checked={!!required} onChange={(next) => tls.mutate({ p: proxy, on: next })} />}
          </SettingRow>
        </div>
      )}
      <ConfirmDialog
        open={closing}
        onOpenChange={setClosing}
        title={`Close ${service.name} to the internet?`}
        description="Clients outside Servera lose access. Services that use the public address keep it until they are deployed again."
        confirmLabel="Close"
        danger
        loading={close.isPending}
        onConfirm={() => proxy && close.mutate(proxy)}
      />
    </>
  )
}
