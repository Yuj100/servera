package server

import (
	"net/http"

	"github.com/google/uuid"
)

var resourceRoutes = []route{
	{Method: http.MethodDelete, Path: "/domains/{domainID}", Access: accessMember, NoAsk: changesBack,
		Request: domainParams{}, Status: http.StatusNoContent, Handler: (*Server).deleteDomain},
	{Method: http.MethodPost, Path: "/domains/{domainID}/check", Access: accessViewer, NoAsk: changesNone,
		Request: domainParams{}, Response: Domain{}, Handler: (*Server).recheckDomain},
	{Method: http.MethodGet, Path: "/domains/{domainID}/cloudflare", Access: accessAdmin,
		Description: "Shows the changes Cloudflare would make to set up a custom domain. Also requires an instance admin.",
		Request:     domainParams{}, Response: CloudflarePlan{}, Handler: (*Server).getDomainCloudflare},
	{Method: http.MethodPost, Path: "/domains/{domainID}/cloudflare", Access: accessAdmin, NoAsk: changesBack,
		Description: "Applies the reviewed Cloudflare plan. Also requires an instance admin. 409 if the records changed since review.",
		Request:     applyDomainCloudflareRequest{}, Response: Domain{}, Handler: (*Server).applyDomainCloudflare},
	{Method: http.MethodPost, Path: "/domains/{domainID}/cloudflare/revert", Access: accessAdmin, NoAsk: changesBack,
		Description: "Restores the Cloudflare records that Servera replaced. Also requires an instance admin.",
		Request:     domainParams{}, Response: Domain{}, Handler: (*Server).revertDomainCloudflare},
	{Method: http.MethodPost, Path: "/domains/{domainID}/cloudflare/proxy", Access: accessAdmin, NoAsk: changesBack,
		Description: "Sets Cloudflare proxying for the records created by Servera. Enabling proxying requires a live domain. Also requires an instance admin.",
		Request:     proxyDomainCloudflareRequest{}, Response: Domain{}, Handler: (*Server).proxyDomainCloudflare},

	{Method: http.MethodPatch, Path: "/webhooks/{webhookID}", Access: accessAdmin, NoAsk: changesBack,
		Request: updateWebhookRequest{}, Response: Webhook{}, Handler: (*Server).updateWebhook},
	{Method: http.MethodDelete, Path: "/webhooks/{webhookID}", Access: accessAdmin, NoAsk: changesBack,
		Request: webhookParams{}, Status: http.StatusNoContent, Handler: (*Server).deleteWebhook},
	{Method: http.MethodPost, Path: "/webhooks/{webhookID}/test", Access: accessMember, NoAsk: changesNone,
		Description: "Sends a test event and returns its delivery outcome.",
		Request:     webhookParams{}, Response: WebhookDelivery{}, Handler: (*Server).testWebhook},
	{Method: http.MethodGet, Path: "/webhooks/{webhookID}/deliveries", Access: accessViewer,
		Request: webhookParams{}, Response: []WebhookDelivery{}, Handler: (*Server).listWebhookDeliveries},

	{Method: http.MethodPatch, Path: "/monitors/{monitorID}", Access: accessMember, NoAsk: changesBack,
		Request: updateMonitorRequest{}, Response: Monitor{}, Handler: (*Server).updateMonitor},
	{Method: http.MethodDelete, Path: "/monitors/{monitorID}", Access: accessMember, NoAsk: changesBack,
		Request: monitorParams{}, Status: http.StatusNoContent, Handler: (*Server).deleteMonitor},

	{Method: http.MethodPatch, Path: "/tcp-proxies/{proxyID}", Access: accessMember, NoAsk: changesBack,
		Description: "Sets whether clients must use TLS. Requiring TLS is available for supported database proxies.",
		Request:     updateTCPProxyRequest{}, Response: TCPProxy{}, Handler: (*Server).updateTCPProxy},
	{Method: http.MethodDelete, Path: "/tcp-proxies/{proxyID}", Access: accessMember, NoAsk: changesBack,
		Request: tcpProxyParams{}, Status: http.StatusNoContent, Handler: (*Server).deleteTCPProxy},

	{Method: http.MethodPost, Path: "/backups/{backupID}/restore", Access: accessAdmin, Ask: askRestore,
		Description: "Restores the backup in place, to its end even when the client leaves. A logical database restore takes a safety backup first. Answered at once, and restore in the service's recovery says how it goes. With wait=true, waits for the end.",
		Request:     restoreParams{}, Response: restoreStarted{}, Status: http.StatusAccepted,
		AlternateStatus: http.StatusNoContent, Handler: (*Server).restore},
	{Method: http.MethodGet, Path: "/backups/{backupID}/download", Access: accessAdmin,
		Description: "The backup's file, from the server that keeps it or, decrypted, from its copy elsewhere. Supports Range.",
		Request:     backupParams{}, ResponseContentType: "application/octet-stream", Handler: (*Server).downloadBackup},
	{Method: http.MethodDelete, Path: "/backups/{backupID}", Access: accessAdmin, NoAsk: personOnly,
		Description: "Deletes the backup and its copy elsewhere, for good: it needs a session or a paired app, and answers 403 to an API token. The copy in a storage that is not set any more is deleted once that storage is set again. 409 while the backup is being made, while previews start with it, or while its server is offline.",
		Request:     backupParams{}, Status: http.StatusNoContent, Handler: (*Server).deleteBackup},
}

type domainParams struct {
	DomainID uuid.UUID `path:"domainID" json:"-"`
}

type webhookParams struct {
	WebhookID uuid.UUID `path:"webhookID" json:"-"`
}

type monitorParams struct {
	MonitorID uuid.UUID `path:"monitorID" json:"-"`
}

type tcpProxyParams struct {
	ProxyID uuid.UUID `path:"proxyID" json:"-"`
}

type backupParams struct {
	BackupID uuid.UUID `path:"backupID" json:"-"`
}
