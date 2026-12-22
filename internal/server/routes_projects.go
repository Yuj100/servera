package server

import "net/http"

var projectRoutes = []route{
	{Method: http.MethodGet, Path: "/projects", Access: accessSignedIn,
		Response: []projectListItem{}, Handler: (*Server).listProjects},
	{Method: http.MethodPost, Path: "/projects", Access: accessMember, NoAsk: onlyAdds,
		Description: "Requires at least a member role in the destination workspace. Restricted tokens cannot create projects.",
		Request:     createProjectRequest{}, Response: createProjectResponse{}, Status: http.StatusCreated, Handler: (*Server).createProject},
	{Method: http.MethodGet, Path: "/projects/{projectID}", Access: accessViewer,
		Request: projectParams{}, Response: projectDetail{}, Handler: (*Server).getProject},
	{Method: http.MethodPatch, Path: "/projects/{projectID}", Access: accessAdmin, NoAsk: changesBack,
		Request: updateProjectRequest{}, Response: Project{}, Handler: (*Server).updateProject},
	{Method: http.MethodDelete, Path: "/projects/{projectID}", Access: accessOwner, Ask: askDeleteProject,
		Description: "Makes a final backup of each running database. A failed backup prevents deletion and returns 409 final_backup_failed unless skipFinalBackup is true.",
		Request:     deleteProjectRequest{}, Status: http.StatusNoContent, Handler: (*Server).deleteProject},

	{Method: http.MethodPut, Path: "/projects/{projectID}/favorite", Access: accessViewer, NoAsk: ownAccount,
		Description: "Stars the project for the caller.",
		Request:     projectParams{}, Status: http.StatusNoContent, Handler: (*Server).favoriteProject},
	{Method: http.MethodDelete, Path: "/projects/{projectID}/favorite", Access: accessViewer, NoAsk: ownAccount,
		Description: "Unstars the project for the caller.",
		Request:     projectParams{}, Status: http.StatusNoContent, Handler: (*Server).unfavoriteProject},

	{Method: http.MethodGet, Path: "/projects/{projectID}/logo", Access: accessViewer,
		Request: projectLogoParams{}, ResponseContentType: logoContentTypes, Handler: (*Server).projectLogo},
	{Method: http.MethodPut, Path: "/projects/{projectID}/logo", Access: accessAdmin, NoAsk: changesBack,
		Description: "Uploads a square PNG or JPEG, 16 to 1024 pixels per side and at most 256 KiB.",
		Request:     projectParams{}, RequestContentType: logoContentTypes,
		Status: http.StatusNoContent, Handler: (*Server).setProjectLogo},
	{Method: http.MethodDelete, Path: "/projects/{projectID}/logo", Access: accessAdmin, NoAsk: changesBack,
		Request: projectParams{}, Status: http.StatusNoContent, Handler: (*Server).deleteProjectLogo},

	{Method: http.MethodPost, Path: "/projects/{projectID}/environments", Access: accessAdmin, NoAsk: onlyAdds,
		Request: createEnvironmentRequest{}, Response: Environment{}, Status: http.StatusCreated, Handler: (*Server).createEnvironment},
	{Method: http.MethodPatch, Path: "/projects/{projectID}/environments/{environmentID}", Access: accessAdmin, NoAsk: changesBack,
		Description: "Renames the environment and changes its slug to match.",
		Request:     renameEnvironmentRequest{}, Response: Environment{}, Handler: (*Server).renameEnvironment},
	{Method: http.MethodDelete, Path: "/projects/{projectID}/environments/{environmentID}", Access: accessAdmin, Ask: askDeleteEnvironment,
		Description: "Makes a final backup of each running database, except in a preview. A failed backup prevents deletion and returns 409 final_backup_failed unless skipFinalBackup is true. Returns 409 also if the environment is the project's last.",
		Request:     deleteEnvironmentRequest{}, Status: http.StatusNoContent, Handler: (*Server).deleteEnvironment},

	{Method: http.MethodGet, Path: "/projects/{projectID}/canvas", Access: accessViewer,
		Request: projectEnvParams{}, Response: canvas{}, Handler: (*Server).canvas},
	{Method: http.MethodGet, Path: "/projects/{projectID}/shared-variables", Access: accessMember,
		Request: projectEnvParams{}, Response: sharedVariables{}, Handler: (*Server).getSharedVariables},
	{Method: http.MethodPatch, Path: "/projects/{projectID}/shared-variables", Access: accessMember, Ask: askSharedVariables,
		Request: patchSharedVariablesRequest{}, Status: http.StatusNoContent, Handler: (*Server).patchSharedVariables},
}

type projectLogoParams struct {
	projectParams
	Version string `query:"v" json:"-" description:"Version used to cache the logo URL."`
}
