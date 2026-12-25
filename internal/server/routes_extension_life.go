package server

import "net/http"

// Installing, changing, updating and removing extensions (ADR 0129). An API token does none of it: what an
// extension may do is for a person to agree to.
var extensionLifeRoutes = []route{
	{Method: http.MethodGet, Path: "/extensions/catalog", Access: accessInstanceAdmin,
		Description: "The extensions that Servera has reviewed.",
		Response:    []CatalogExtension{}, Handler: (*Server).extensionCatalog},
	{Method: http.MethodPost, Path: "/extensions/preview", Access: accessInstanceAdmin, NoAsk: changesNone,
		Description: "What installing an extension, or updating one, would bring: the file and the image as they are now, and a consent that stands for all of it. Nothing is installed.",
		Request:     previewExtensionRequest{}, Response: ExtensionPreview{}, Handler: (*Server).previewExtension},
	{Method: http.MethodPost, Path: "/extensions", Access: accessInstanceAdmin, NoAsk: personOnly,
		Description: "Installs what the preview showed: everything, or nothing. 409 with the code changed and a new preview when anything on it is different now. 422 with fields when a setting does not fit. Requires a dashboard session, or a paired app that has just confirmed the password.",
		Request:     installExtensionRequest{}, Response: Extension{}, Status: http.StatusCreated, AlternateStatus: http.StatusConflict, AlternateResponse: extensionOfferChanged{}, Handler: (*Server).installExtension},
	{Method: http.MethodPatch, Path: "/extensions/{extensionID}", Access: accessInstanceAdmin, NoAsk: personOnly,
		Description: "Changes the projects it may see, or its settings. Requires a dashboard session, or a paired app that has just confirmed the password.",
		Request:     changeExtensionRequest{}, Response: Extension{}, Handler: (*Server).changeExtension},
	{Method: http.MethodPost, Path: "/extensions/{extensionID}/update", Access: accessInstanceAdmin, NoAsk: personOnly,
		Description: "Runs the version the preview for this extension showed. The present one is kept for back. 409 with the code changed and a new preview when anything on it is different now. Requires a dashboard session, or a paired app that has just confirmed the password.",
		Request:     updateExtensionRequest{}, Response: Extension{}, AlternateStatus: http.StatusConflict, AlternateResponse: extensionOfferChanged{}, Handler: (*Server).updateExtension},
	{Method: http.MethodPost, Path: "/extensions/{extensionID}/back", Access: accessInstanceAdmin, NoAsk: personOnly,
		Description: "Runs the version before the last update again, with its permissions, on the data as it is now. Requires a dashboard session, or a paired app that has just confirmed the password.",
		Request:     extensionParams{}, Response: Extension{}, Handler: (*Server).backExtension},
	{Method: http.MethodDelete, Path: "/extensions/{extensionID}", Access: accessInstanceAdmin, NoAsk: personOnly,
		Description: "Removes it at once when it has nothing in other apps. Otherwise it is asked to clean up, and goes when it has; anyway removes it now and says what is left. Its data can be put back for as long as that of a deleted project. Requires a dashboard session or a paired app's token.",
		Request:     removeExtensionRequest{}, Response: removedExtension{}, Handler: (*Server).removeExtension},
}
