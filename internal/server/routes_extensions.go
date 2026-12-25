package server

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/extui"
)

// What the dashboard and the apps read of extensions, and what a person presses in them (ADR 0129).
var extensionClientRoutes = []route{
	{Method: http.MethodGet, Path: "/extensions", Access: accessInstanceAdmin,
		Response: []Extension{}, Handler: (*Server).listExtensions},
	{Method: http.MethodPost, Path: "/extensions/development", Access: accessInstanceAdmin, NoAsk: personOnly,
		Description: "Gives an extension that runs on somebody's computer an address and a token for 30 days. A development installation of the same name is replaced; 409 when an installed one has it. Requires a dashboard session or a paired app's token.",
		Request:     developExtensionRequest{}, Response: developExtensionResponse{}, Status: http.StatusCreated, Handler: (*Server).developExtension},
	{Method: http.MethodGet, Path: "/extensions/{extensionID}", Access: accessInstanceAdmin,
		Request: extensionParams{}, Response: Extension{}, Handler: (*Server).getExtension},
	{Method: http.MethodGet, Path: "/extensions/{extensionID}/pages/{page}", Access: accessInstanceAdmin,
		Description: "A page as the extension last sent it, ready to be drawn. The extension is not asked. With an ETag: 304 when it is the page the caller has.",
		Request:     extensionPageRequest{}, Response: extui.View{}, Handler: (*Server).getExtensionPage},
	{Method: http.MethodPost, Path: "/extensions/{extensionID}/presses", Access: accessInstanceAdmin, NoAsk: personOnly,
		Description: "Presses a button of a page. The same key is the same press, and is answered with it. 409 with the code changed when the button is no longer what the person saw: read the page again. 422 with fields when an answer does not fit. Requires a dashboard session or a paired app's token.",
		Request:     pressExtensionRequest{}, Response: ExtensionPress{}, Handler: (*Server).pressExtension},
	{Method: http.MethodGet, Path: "/extensions/{extensionID}/presses/{pressID}", Access: accessInstanceAdmin,
		Description: "With wait, answers when the press has ended, or after that many seconds.",
		Request:     getPressRequest{}, Response: ExtensionPress{}, Handler: (*Server).getExtensionPress},
}

type extensionParams struct {
	ExtensionID uuid.UUID `path:"extensionID" json:"-"`
}

// Extension is an extension as the dashboard and the apps show it.
type Extension struct {
	ID            uuid.UUID              `json:"id"`
	Name          string                 `json:"name"`
	About         string                 `json:"about"`
	Version       string                 `json:"version"`
	Standing      ExtensionStanding      `json:"standing"`
	State         string                 `json:"state" enum:"installed,leaving"`
	Tone          string                 `json:"tone" enum:"success,warning,danger,neutral"`
	Busy          bool                   `json:"busy" description:"Its dot moves."`
	Label         string                 `json:"label" description:"How it is, ready to be shown."`
	HeardAt       *time.Time             `json:"heardAt" description:"Its last sign of life."`
	Answers       bool                   `json:"answers" description:"False when it was not heard from for two minutes: its pages are still shown, its buttons are off."`
	Permissions   []ExtensionGrant       `json:"permissions" nullable:"false"`
	Projects      []extensionProject     `json:"projects" nullable:"false" description:"Those its permissions hold for."`
	Settings      []ExtensionSetting     `json:"settings" nullable:"false"`
	BuildServers  *ExtensionBuildServers `json:"buildServers,omitempty" description:"Only where it adds build servers: how many it may have."`
	Source        string                 `json:"source" description:"The address of its Compose file."`
	PublicURL     string                 `json:"publicUrl"`
	Development   bool                   `json:"development" description:"It runs on somebody's computer."`
	ProjectID     *uuid.UUID             `json:"projectId"`
	EnvironmentID *uuid.UUID             `json:"environmentId"`
	ServiceID     *uuid.UUID             `json:"serviceId"`
	Update        *ExtensionUpdate       `json:"update,omitempty"`
	CanGoBack     bool                   `json:"canGoBack"`
	Left          []string               `json:"left,omitempty" description:"What Remove Anyway would leave behind."`
}

type ExtensionStanding struct {
	Reviewed bool   `json:"reviewed" description:"Servera read exactly this version."`
	From     string `json:"from" description:"The host and path of its file. Empty in development."`
}

type ExtensionGrant struct {
	Permission string `json:"permission"`
	Title      string `json:"title"`
	Note       string `json:"note"`
	Projects   bool   `json:"projects" description:"It holds for the projects that a person chooses."`
}

type ExtensionSetting struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Value    string `json:"value,omitempty" description:"Never that of a secret."`
	Secret   bool   `json:"secret"`
	Required bool   `json:"required"`
	Set      bool   `json:"set"`
	Group    string `json:"group,omitempty" description:"Those of one group are all filled in, or none is."`
}

type extensionPageRequest struct {
	extensionParams
	Page  string `path:"page" json:"-"`
	Level int    `query:"level" json:"-" description:"The newest level of blocks the caller can draw; 1 when omitted. Newer blocks are said in older ones."`
}

type pressExtensionRequest struct {
	extensionParams
	Key    string         `json:"key" description:"Made by the caller for each press."`
	Page   string         `json:"page"`
	Action string         `json:"action"`
	Block  string         `json:"block,omitempty"`
	Row    string         `json:"row,omitempty"`
	Seen   string         `json:"seen" description:"As the button has it."`
	Input  map[string]any `json:"input,omitempty" description:"The answers of its dialog, by field."`
}

type getPressRequest struct {
	extensionParams
	PressID uuid.UUID `path:"pressID" json:"-"`
	Wait    int       `query:"wait" json:"-" description:"Seconds, at most 30."`
}

// ExtensionPress is what became of a press.
type ExtensionPress struct {
	ID     uuid.UUID         `json:"id"`
	State  string            `json:"state" enum:"waiting,taken,done,failed,not-taken,unknown" description:"not-taken: nobody took it, and nothing was done. unknown: it was taken, and nothing was heard since."`
	Say    string            `json:"say,omitempty" description:"Words for the person."`
	Open   string            `json:"open,omitempty" description:"The page to open now."`
	Fields map[string]string `json:"fields,omitempty" description:"What is wrong, by field."`
}

// pressRefused is why a press was not taken from the person.
type pressRefused struct {
	apiError
	Fields map[string]string `json:"fields,omitempty"`
}

type developExtensionRequest struct {
	Compose  string      `json:"compose" description:"Its Compose file."`
	Projects []uuid.UUID `json:"projects,omitempty"`
}

type developExtensionResponse struct {
	Extension Extension `json:"extension"`
	URL       string    `json:"url" description:"Its SERVERA_EXTENSION_URL."`
	Token     string    `json:"token" description:"Its SERVERA_EXTENSION_TOKEN, shown only here."`
	ExpiresAt time.Time `json:"expiresAt"`
}
