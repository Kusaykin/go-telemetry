package handler_test

import (
	"bytes"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Kusaykin/go-telemetry/internal/handler"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.yaml.in/yaml/v3"
)

const openAPIFile = "../../api/openapi.yaml"

// undocumentedRoutes — маршруты, которых намеренно нет в описании API.
var undocumentedRoutes = map[string]string{
	"POST /update":                "то же, что POST /update/",
	"POST /update/{type}/{name}/": "никогда не обновляет метрику: не передано значение",
}

// Структуры повторяют формат OpenAPI в том объёме, который нужен api/openapi.yaml.
type (
	apiDocument struct {
		OpenAPI string `yaml:"openapi"`
		Info    struct {
			Title       string `yaml:"title"`
			Version     string `yaml:"version"`
			Description string `yaml:"description"`
		} `yaml:"info"`
		Servers []struct {
			URL         string `yaml:"url"`
			Description string `yaml:"description"`
		} `yaml:"servers"`
		Tags []struct {
			Name        string `yaml:"name"`
			Description string `yaml:"description"`
		} `yaml:"tags"`
		Paths      map[string]map[string]apiOperation `yaml:"paths"`
		Components struct {
			Parameters map[string]apiParameter `yaml:"parameters"`
			Headers    map[string]apiHeader    `yaml:"headers"`
			Responses  map[string]apiResponse  `yaml:"responses"`
			Examples   map[string]apiExample   `yaml:"examples"`
			Schemas    map[string]apiSchema    `yaml:"schemas"`
		} `yaml:"components"`
	}

	apiOperation struct {
		Tags        []string       `yaml:"tags"`
		OperationID string         `yaml:"operationId"`
		Summary     string         `yaml:"summary"`
		Description string         `yaml:"description"`
		Parameters  []apiParameter `yaml:"parameters"`
		RequestBody struct {
			Required bool                `yaml:"required"`
			Content  map[string]apiMedia `yaml:"content"`
		} `yaml:"requestBody"`
		Responses map[string]apiResponse `yaml:"responses"`
	}

	apiParameter struct {
		Ref         string    `yaml:"$ref"`
		Name        string    `yaml:"name"`
		In          string    `yaml:"in"`
		Required    bool      `yaml:"required"`
		Description string    `yaml:"description"`
		Schema      apiSchema `yaml:"schema"`
		Example     any       `yaml:"example"`
	}

	apiResponse struct {
		Ref         string               `yaml:"$ref"`
		Description string               `yaml:"description"`
		Headers     map[string]apiHeader `yaml:"headers"`
		Content     map[string]apiMedia  `yaml:"content"`
	}

	apiHeader struct {
		Ref         string    `yaml:"$ref"`
		Description string    `yaml:"description"`
		Schema      apiSchema `yaml:"schema"`
	}

	apiMedia struct {
		Schema   apiSchema             `yaml:"schema"`
		Example  any                   `yaml:"example"`
		Examples map[string]apiExample `yaml:"examples"`
	}

	apiExample struct {
		Ref     string `yaml:"$ref"`
		Summary string `yaml:"summary"`
		Value   any    `yaml:"value"`
	}

	apiSchema struct {
		Ref           string               `yaml:"$ref"`
		Type          string               `yaml:"type"`
		Format        string               `yaml:"format"`
		Description   string               `yaml:"description"`
		Pattern       string               `yaml:"pattern"`
		Enum          []string             `yaml:"enum"`
		MinLength     int                  `yaml:"minLength"`
		MaxLength     int                  `yaml:"maxLength"`
		Required      []string             `yaml:"required"`
		Properties    map[string]apiSchema `yaml:"properties"`
		Items         *apiSchema           `yaml:"items"`
		OneOf         []apiSchema          `yaml:"oneOf"`
		Example       any                  `yaml:"example"`
		Discriminator struct {
			PropertyName string            `yaml:"propertyName"`
			Mapping      map[string]string `yaml:"mapping"`
		} `yaml:"discriminator"`
	}
)

func TestOpenAPIDescribesAllRoutes(t *testing.T) {
	routes, ok := handler.NewRouter(newFakeStorage(), nil, zap.NewNop(), "", nil).(chi.Routes)
	require.True(t, ok)

	var registered []string
	require.NoError(t, chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		name := method + " " + route
		if _, skip := undocumentedRoutes[name]; !skip {
			registered = append(registered, name)
		}

		return nil
	}))

	var documented []string
	for path, operations := range loadOpenAPI(t).Paths {
		for method := range operations {
			documented = append(documented, strings.ToUpper(method)+" "+path)
		}
	}

	assert.ElementsMatch(t, registered, documented, "маршруты роутера и api/openapi.yaml должны совпадать")
}

func TestOpenAPIRefsExist(t *testing.T) {
	data, err := os.ReadFile(openAPIFile)
	require.NoError(t, err)

	var root any
	require.NoError(t, yaml.Unmarshal(data, &root))

	refs := collectRefs(root)
	require.NotEmpty(t, refs)

	for _, ref := range refs {
		assert.True(t, refExists(root, ref), "ссылка %q никуда не ведёт", ref)
	}
}

func TestOpenAPIOperations(t *testing.T) {
	doc := loadOpenAPI(t)
	pathParam := regexp.MustCompile(`\{(\w+)\}`)

	for path, operations := range doc.Paths {
		var inPath []string
		for _, m := range pathParam.FindAllStringSubmatch(path, -1) {
			inPath = append(inPath, m[1])
		}

		for method, op := range operations {
			t.Run(strings.ToUpper(method)+" "+path, func(t *testing.T) {
				var described []string
				for _, p := range op.Parameters {
					if p.Ref != "" {
						p = doc.Components.Parameters[refName(p.Ref)]
					}

					if p.In == "path" {
						described = append(described, p.Name)
						assert.True(t, p.Required, "параметр пути %s должен быть обязательным", p.Name)
					}
				}
				assert.ElementsMatch(t, inPath, described, "параметры в адресе и в parameters должны совпадать")

				assert.NotEmpty(t, op.Responses, "не описаны ответы")
				for status, r := range op.Responses {
					if r.Ref != "" {
						r = doc.Components.Responses[refName(r.Ref)]
					}

					assert.NotEmpty(t, r.Description, "у ответа %s нет описания", status)
				}
			})
		}
	}
}

func loadOpenAPI(t *testing.T) apiDocument {
	t.Helper()

	data, err := os.ReadFile(openAPIFile)
	require.NoError(t, err)

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	var doc apiDocument
	require.NoError(t, decoder.Decode(&doc))

	return doc
}

// collectRefs возвращает все ссылки: значения $ref и строки вида #/… в
// discriminator.mapping.
func collectRefs(node any) []string {
	var refs []string

	switch node := node.(type) {
	case map[string]any:
		for key, value := range node {
			if s, ok := value.(string); ok && (key == "$ref" || strings.HasPrefix(s, "#/")) {
				refs = append(refs, s)
			}

			refs = append(refs, collectRefs(value)...)
		}
	case []any:
		for _, value := range node {
			refs = append(refs, collectRefs(value)...)
		}
	}

	return refs
}

func refExists(root any, ref string) bool {
	path, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return false
	}

	node := root
	for key := range strings.SplitSeq(path, "/") {
		fields, ok := node.(map[string]any)
		if !ok {
			return false
		}

		if node, ok = fields[key]; !ok {
			return false
		}
	}

	return true
}

func refName(ref string) string {
	return ref[strings.LastIndex(ref, "/")+1:]
}
