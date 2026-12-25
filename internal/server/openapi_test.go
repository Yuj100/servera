package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/swaggest/jsonschema-go"
	openapi "github.com/swaggest/openapi-go"
	"github.com/swaggest/openapi-go/openapi31"

	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/extui"
	"github.com/servera-build/servera/internal/plan"
)

// openAPIFile is the committed document: TestOpenAPI fails when it differs from declaredRoutes,
// and UPDATE_OPENAPI=1 (make openapi) writes it instead.
const openAPIFile = "../../docs/api/openapi.json"

func TestOpenAPI(t *testing.T) {
	got, err := openAPIDocument()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("UPDATE_OPENAPI") == "1" {
		if err := os.WriteFile(openAPIFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(openAPIFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is not the document declaredRoutes make: run `make openapi` and commit the result", openAPIFile)
	}
}

func TestServeOpenAPI(t *testing.T) {
	want, err := os.ReadFile(openAPIFile)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	(&Server{}).routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/openapi.json", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" || !bytes.Equal(rec.Body.Bytes(), want) {
		t.Errorf("GET /api/v1/openapi.json did not serve the committed document (status %d)", rec.Code)
	}
}

// A table page describes its columns, while a query result just names them. Raw
// MongoDB documents must still be objects in the generated client.
func TestOpenAPIDatabasePages(t *testing.T) {
	document, err := openAPIDocument()
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Type  json.RawMessage
					AnyOf []struct {
						Type string
						Ref  string `json:"$ref"`
					}
					Items struct {
						Ref  string `json:"$ref"`
						Type json.RawMessage
					}
				}
			}
		}
	}
	if err := json.Unmarshal(document, &spec); err != nil {
		t.Fatal(err)
	}
	schemas := spec.Components.Schemas
	// A database may have neither a rebuild nor a takeover. An outer type: object
	// would reject null even when one of the alternatives explicitly allows it.
	for _, field := range []struct{ schema, name, ref string }{
		{"PGVersionInfo", "rebuild", "Rebuild"},
		{"StandbyStatus", "takeover", "TakeoverView"},
	} {
		prop := schemas[field.schema].Properties[field.name]
		var nullable, referenced bool
		for _, option := range prop.AnyOf {
			nullable = nullable || option.Type == "null"
			referenced = referenced || option.Ref == "#/components/schemas/"+field.ref
		}
		if len(prop.Type) != 0 || !nullable || !referenced {
			t.Errorf("%s.%s must accept null or %s", field.schema, field.name, field.ref)
		}
	}
	if got := schemas["RowsPage"].Properties["columns"].Items.Ref; got != "#/components/schemas/PgColumn" {
		t.Errorf("table column schema = %q, want PgColumn", got)
	}
	if got := schemas["ResultSet"].Properties["columns"].Items.Type; string(got) != `"string"` {
		t.Errorf("query column type = %q, want string", got)
	}
	if got := schemas["MongoPage"].Properties["documents"].Items.Ref; got != "#/components/schemas/MongoDocumentResponse" {
		t.Errorf("document schema = %q, want MongoDocumentResponse", got)
	}
}

// openAPIDocument reflects the declared routes' Go types into OpenAPI 3.1, with the rules of ADR 0046.
func openAPIDocument() ([]byte, error) {
	r := openapi31.NewReflector()
	r.SpecEns().Info.
		WithTitle("Servera API").
		WithVersion("v1").
		WithDescription("The HTTP API excluding streams and the terminal WebSocket (ADR 0046). Each operation's x-servera-access identifies public, signed-in, instance-admin or role-based access. " +
			"New fields and new values can appear in any release: a client must accept those it does not know. docs/guides/api-tokens.md says what stays stable.")
	r.SpecEns().WithServers(openapi31.Server{URL: "/api/v1"})
	// UUIDs: a string with format uuid, written in place.
	r.JSONSchemaReflector().AddTypeMapping(uuid.UUID{}, uuidSchema(""))
	r.JSONSchemaReflector().InlineDefinition(uuidSchema(""))
	// Log attributes and MongoDB documents carry arbitrary JSON object fields.
	r.JSONSchemaReflector().AddTypeMapping(mongoDocumentResponse{}, jsonObjectSchema{})
	r.JSONSchemaReflector().AddTypeMapping(logRecordAttributes{}, jsonObjectSchema{})
	r.JSONSchemaReflector().AddTypeMapping(nodeCapacity{}, nodeCapacitySchema{})
	r.JSONSchemaReflector().AddTypeMapping(listNodesResponse{}, jsonschema.AnyOf([]nodeSummary{}, []clusterNode{}))
	r.DefaultOptions = append(r.DefaultOptions,
		// Names: a schema is named after its Go type, without the package, starting upper case.
		jsonschema.InterceptDefName(func(t reflect.Type, _ string) string {
			// Compose has its own Service, Variable and Volume types.
			if t.PkgPath() == reflect.TypeOf(compose.Plan{}).PkgPath() {
				return "Compose" + t.Name()
			}
			// So does the planner: App, Database, Left, Variable, and Plan itself.
			if t.PkgPath() == reflect.TypeOf(plan.Plan{}).PkgPath() && t.Name() != "Plan" {
				return "Plan" + t.Name()
			}
			// What an extension's page is made of: View is ExtensionPage, ViewRow ExtensionPageRow.
			if t.PkgPath() == reflect.TypeOf(extui.View{}).PkgPath() {
				return "ExtensionPage" + strings.TrimPrefix(t.Name(), "View")
			}
			first, size := utf8.DecodeRuneInString(t.Name())
			return string(unicode.ToUpper(first)) + t.Name()[size:]
		}),
		// Fixed arrays carry their length, for example [row, column] in a query result.
		jsonschema.InterceptSchema(func(p jsonschema.InterceptSchemaParams) (bool, error) {
			if p.Processed && p.Value.Kind() == reflect.Array && p.Schema.HasType(jsonschema.Array) {
				n := int64(p.Value.Len())
				p.Schema.WithMinItems(n).WithMaxItems(n)
			}
			return false, nil
		}),
		// Required or optional: a field without omitempty is required.
		jsonschema.InterceptProp(func(p jsonschema.InterceptPropParams) error {
			if !p.Processed || p.ParentSchema == nil {
				return nil
			}
			if tag, ok := p.Field.Tag.Lookup("json"); ok && !strings.Contains(tag, "omitempty") {
				p.ParentSchema.Required = append(p.ParentSchema.Required, p.Name)
			}
			return nil
		}),
		// Null: a pointer, slice or map without omitempty may be null, as Go sends nil; with
		// omitempty a nil is left out, never null.
		jsonschema.InterceptNullability(func(p jsonschema.InterceptNullabilityParams) {
			// With **T, omitempty applies to the outer pointer only. A present field
			// can still hold null (for example a database's earliest recovery time).
			doublePointer := p.Type.Kind() == reflect.Ptr && p.Type.Elem().Kind() == reflect.Ptr
			switch {
			case p.OmitEmpty && !doublePointer && !p.NullAdded:
				p.Schema.RemoveType(jsonschema.Null)
			case p.Type.Kind() == reflect.Ptr && p.Schema.Ref != nil && !p.NullAdded:
				ref := *p.Schema
				ref.Type = nil
				*p.Schema = jsonschema.Schema{AnyOf: []jsonschema.SchemaOrBool{jsonschema.Null.ToSchemaOrBool(), ref.ToSchemaOrBool()}}
			}
		}),
		func(rc *jsonschema.ReflectContext) {
			// Wrap nullable references in InterceptNullability above. The default
			// envelope keeps type: object alongside anyOf, excluding null.
			rc.EnvelopNullability = false
			// Keep the type mapping for a document that embeds json.RawMessage.
			rc.SkipEmbeddedMapsSlices = true
		},
	)
	for _, rt := range declaredRoutes {
		oc, err := r.NewOperationContext(rt.Method, rt.Path)
		if err != nil {
			return nil, err
		}
		id := rt.OperationID
		if id == "" {
			id = handlerName(rt.Handler)
		}
		oc.SetID(id)
		oc.SetDescription(rt.Description)
		oc.AddReqStructure(rt.Request)
		if rt.RequestContentType != "" {
			for _, mime := range strings.Split(rt.RequestContentType, ",") {
				oc.AddReqStructure(nil, func(cu *openapi.ContentUnit) {
					cu.ContentType, cu.Format = mime, "binary"
				})
			}
		}
		oc.AddRespStructure(rt.Response, openapi.WithHTTPStatus(rt.status()), openapi.WithCustomize(func(c openapi.ContentOrReference) {
			if rt.ResponseContentType != "" {
				response := c.(*openapi31.ResponseOrReference).Response
				response.Content = make(map[string]openapi31.MediaType)
				for _, mime := range strings.Split(rt.ResponseContentType, ",") {
					schema := map[string]any{"type": "string"}
					if mime != "text/html" && mime != "image/svg+xml" {
						schema["format"] = "binary"
					}
					response.Content[mime] = openapi31.MediaType{Schema: schema}
				}
				return
			}
			// The reflector dereferences top-level pointers. A nil result is JSON null.
			if reflect.ValueOf(rt.Response).Kind() == reflect.Ptr {
				content := c.(*openapi31.ResponseOrReference).Response.Content
				media := content["application/json"]
				media.Schema = map[string]any{"anyOf": []any{media.Schema, map[string]string{"type": "null"}}}
				content["application/json"] = media
			}
		}))
		if rt.AlternateStatus != 0 {
			oc.AddRespStructure(rt.AlternateResponse, openapi.WithHTTPStatus(rt.AlternateStatus))
		}
		if rt.Ask != nil { // it may wait for a person (ADR 0108)
			oc.AddRespStructure(heldCall{}, openapi.WithHTTPStatus(http.StatusConflict))
		}
		oc.AddRespStructure(apiError{}, func(cu *openapi.ContentUnit) { cu.IsDefault = true })
		op := oc.(openapi31.OperationExposer).Operation()
		op.WithMapOfAnythingItem("x-servera-access", string(rt.Access))
		if rt.Ask != nil {
			op.WithMapOfAnythingItem("x-servera-asks", true)
		}
		if err := r.AddOperation(oc); err != nil {
			return nil, err
		}
		if op.RequestBody != nil && !rt.OptionalBody {
			op.RequestBody.RequestBody.WithRequired(true)
		}
	}
	b, err := json.MarshalIndent(r.Spec, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

type jsonObjectSchema map[string]json.RawMessage

func (jsonObjectSchema) IgnoreTypeName() {}

// uuidSchema describes a uuid.UUID without the sample value the library gives it.
type uuidSchema string

func (uuidSchema) PrepareJSONSchema(s *jsonschema.Schema) error {
	s.WithFormat("uuid")
	return nil
}

// handlerName is a declared handler's method name, such as putConfig: the operation's id.
func handlerName(h func(*Server, http.ResponseWriter, *http.Request)) string {
	name := runtime.FuncForPC(reflect.ValueOf(h).Pointer()).Name()
	return name[strings.LastIndex(name, ".")+1:]
}

// Every operation must have its own client name and expose the access and
// success responses of the route, including uploads.
func TestOpenAPIOperations(t *testing.T) {
	document, err := openAPIDocument()
	if err != nil {
		t.Fatal(err)
	}
	type body struct {
		Content map[string]json.RawMessage
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string
			Access      access `json:"x-servera-access"`
			RequestBody body
			Responses   map[string]body
		}
	}
	if err := json.Unmarshal(document, &spec); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, rt := range declaredRoutes {
		key := rt.Method + " " + rt.Path
		op := spec.Paths[rt.Path][strings.ToLower(rt.Method)]
		if prev := seen[op.OperationID]; op.OperationID == "" || prev != "" {
			t.Errorf("%s has missing or duplicate operation ID %q (previous route %q)", key, op.OperationID, prev)
		}
		seen[op.OperationID] = key
		if op.Access != rt.Access {
			t.Errorf("%s has access %q, want %q", key, op.Access, rt.Access)
		}
		for _, status := range []int{rt.status(), rt.AlternateStatus} {
			if _, ok := op.Responses[strconv.Itoa(status)]; status != 0 && !ok {
				t.Errorf("%s is missing status %d", key, status)
			}
		}
		if rt.RequestContentType != "" {
			for _, mime := range strings.Split(rt.RequestContentType, ",") {
				if op.RequestBody.Content[mime] == nil {
					t.Errorf("%s is missing request media type %s", key, mime)
				}
			}
		}
	}
}

func TestOpenAPILogos(t *testing.T) {
	document, err := openAPIDocument()
	if err != nil {
		t.Fatal(err)
	}
	type mediaType struct {
		Schema struct{ Type, Format string }
	}
	type body struct {
		Content  map[string]mediaType
		Required bool
	}
	var spec struct {
		Paths map[string]map[string]struct {
			RequestBody body
			Responses   map[string]body
		}
	}
	if err := json.Unmarshal(document, &spec); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/workspaces/{workspaceID}/logo", "/projects/{projectID}/logo"} {
		logo := spec.Paths[path]
		upload := logo["put"].RequestBody
		if !upload.Required {
			t.Errorf("%s: the upload body must be required", path)
		}
		for name, content := range map[string]map[string]mediaType{
			"upload":   upload.Content,
			"download": logo["get"].Responses["200"].Content,
		} {
			if len(content) != 2 {
				t.Errorf("%s: the %s lists %d media types, want 2", path, name, len(content))
			}
			for _, mime := range []string{"image/png", "image/jpeg"} {
				if schema := content[mime].Schema; schema.Type != "string" || schema.Format != "binary" {
					t.Errorf("%s: the %s must describe %s as binary data, got %+v", path, name, mime, schema)
				}
			}
		}
	}
}

func (rt route) status() int {
	if rt.Status == 0 {
		return http.StatusOK
	}
	return rt.Status
}
