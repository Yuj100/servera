package server

import "net/http"

var observabilityRoutes = []route{
	{Method: http.MethodGet, Path: "/projects/{projectID}/observability", Access: accessViewer,
		Request: observabilitySeriesRequest{}, Response: SeriesResult{}, Handler: (*Server).observabilitySeries},
	{Method: http.MethodGet, Path: "/projects/{projectID}/observability/usage", Access: accessViewer,
		Request: observabilityUsageRequest{}, Response: Usage{}, Handler: (*Server).observabilityUsage},
	{Method: http.MethodGet, Path: "/projects/{projectID}/observability/http-logs", Access: accessViewer,
		Request: observabilityHTTPLogsRequest{}, Response: observabilityHTTPLogsResponse{}, Handler: (*Server).observabilityHTTPLogs},
	{Method: http.MethodGet, Path: "/projects/{projectID}/logs", Access: accessViewer,
		Request: listLogsRequest{}, Response: logPage{}, Handler: (*Server).listLogs},
	{Method: http.MethodGet, Path: "/projects/{projectID}/logs/histogram", Access: accessViewer,
		Request: logHistogramRequest{}, Response: logHistogramResponse{}, Handler: (*Server).logHistogram},
	{Method: http.MethodGet, Path: "/projects/{projectID}/logs/attributes", Access: accessViewer,
		Request: projectEnvParams{}, Response: logAttributesResponse{}, Handler: (*Server).logAttributes},
	{Method: http.MethodGet, Path: "/projects/{projectID}/logs/{logID}/context", Access: accessViewer,
		Request: logContextRequest{}, Response: logContextResponse{}, Handler: (*Server).logContext},
	{Method: http.MethodGet, Path: "/projects/{projectID}/activity", Access: accessViewer,
		Description: "What happened in the environment and who did it, newest first, 30 at a time: change sets, and the deployments that belong to none.",
		Request:     activityRequest{}, Response: activityResponse{}, Handler: (*Server).environmentActivity},
	{Method: http.MethodGet, Path: "/projects/{projectID}/dashboard", Access: accessViewer,
		Request: projectEnvParams{}, Response: dashboardResponse{}, Handler: (*Server).getDashboard},
	{Method: http.MethodPut, Path: "/projects/{projectID}/dashboard", Access: accessMember, NoAsk: changesBack,
		Request: putDashboardRequest{}, Response: dashboardResponse{}, Handler: (*Server).putDashboard},
}
