package handler_test

import (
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
)

const openAPIFile = "../../api/openapi.yaml"

// undocumentedRoutes — маршруты, которых намеренно нет в описании API.
var undocumentedRoutes = map[string]string{
	"POST /update":                "то же, что POST /update/",
	"POST /update/{type}/{name}/": "никогда не обновляет метрику: не передано значение",
}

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

	assert.ElementsMatch(t, registered, openAPIRoutes(t), "маршруты роутера и api/openapi.yaml должны совпадать")
}

// openAPIRoutes читает из описания API пары «метод путь». Файл разбирается по
// отступам: ради одного теста не нужна зависимость от YAML.
func openAPIRoutes(t *testing.T) []string {
	t.Helper()

	data, err := os.ReadFile(openAPIFile)
	require.NoError(t, err)

	_, paths, ok := strings.Cut(string(data), "\npaths:\n")
	require.True(t, ok, "в описании нет раздела paths")

	var (
		pathLine   = regexp.MustCompile(`^  (/\S*):$`)
		methodLine = regexp.MustCompile(`^    (get|post|put|patch|delete|head|options):$`)

		routes []string
		path   string
	)
	for line := range strings.Lines(paths) {
		line = strings.TrimRight(line, "\r\n")
		if line != "" && !strings.HasPrefix(line, " ") {
			break
		}

		if m := pathLine.FindStringSubmatch(line); m != nil {
			path = m[1]
		} else if m := methodLine.FindStringSubmatch(line); m != nil {
			routes = append(routes, strings.ToUpper(m[1])+" "+path)
		}
	}

	return routes
}
