package handler_test

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/Kusaykin/go-telemetry/internal/compress"
	"github.com/Kusaykin/go-telemetry/internal/handler"
	"github.com/Kusaykin/go-telemetry/internal/repository"
	"github.com/Kusaykin/go-telemetry/internal/sign"
	"go.uber.org/zap"
)

// newExampleServer запускает сервер с хранилищем в памяти. С непустым key
// сервер требует подписанные запросы.
func newExampleServer(key string) *httptest.Server {
	store := repository.NewMemStorage()

	return httptest.NewServer(handler.NewRouter(store, store, zap.NewNop(), key, nil))
}

// printResponse выводит статус и тело ответа.
func printResponse(resp *http.Response, err error) {
	if err != nil {
		fmt.Println(err)
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(strings.TrimSpace(resp.Status + " " + string(body)))
}

// Значение метрики передаётся в URL, тело запроса пустое.
func ExampleHandler_Update() {
	srv := newExampleServer("")
	defer srv.Close()

	printResponse(http.Post(srv.URL+"/update/gauge/Alloc/12.5", "text/plain", nil))
	printResponse(http.Post(srv.URL+"/update/counter/PollCount/3", "text/plain", nil))
	printResponse(http.Post(srv.URL+"/update/counter/PollCount/1.5", "text/plain", nil)) // counter — целое число
	printResponse(http.Post(srv.URL+"/update/gauge//12.5", "text/plain", nil))           // нет имени метрики

	// Output:
	// 200 OK
	// 200 OK
	// 400 Bad Request
	// 404 Not Found
}

// Для counter в ответе возвращается накопленная сумма.
func ExampleHandler_UpdateJSON() {
	srv := newExampleServer("")
	defer srv.Close()

	gauge := `{"id":"Alloc","type":"gauge","value":12.5}`
	counter := `{"id":"PollCount","type":"counter","delta":3}`

	printResponse(http.Post(srv.URL+"/update/", "application/json", strings.NewReader(gauge)))
	printResponse(http.Post(srv.URL+"/update/", "application/json", strings.NewReader(counter)))
	printResponse(http.Post(srv.URL+"/update/", "application/json", strings.NewReader(counter)))

	// Output:
	// 200 OK {"id":"Alloc","type":"gauge","value":12.5}
	// 200 OK {"id":"PollCount","type":"counter","delta":3}
	// 200 OK {"id":"PollCount","type":"counter","delta":6}
}

// Пакет сохраняется целиком: из-за одной некорректной метрики отклоняются все.
func ExampleHandler_Updates() {
	srv := newExampleServer("")
	defer srv.Close()

	batch := `[
		{"id":"Alloc","type":"gauge","value":12.5},
		{"id":"PollCount","type":"counter","delta":3}
	]`
	invalid := `[
		{"id":"Alloc","type":"gauge","value":99},
		{"id":"PollCount","type":"counter"}
	]`

	printResponse(http.Post(srv.URL+"/updates/", "application/json", strings.NewReader(batch)))
	printResponse(http.Post(srv.URL+"/updates/", "application/json", strings.NewReader(invalid)))
	printResponse(http.Get(srv.URL + "/value/gauge/Alloc"))

	// Output:
	// 200 OK {}
	// 400 Bad Request
	// 200 OK 12.5
}

// Так отправляет метрики агент: тело сжато gzip, а подпись считается от данных до
// сжатия.
func ExampleHandler_Updates_signed() {
	const key = "example"

	srv := newExampleServer(key)
	defer srv.Close()

	batch := []byte(`[{"id":"Alloc","type":"gauge","value":12.5}]`)

	zipped, err := compress.Compress(batch)
	if err != nil {
		fmt.Println(err)
		return
	}

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/updates/", bytes.NewReader(zipped))
	if err != nil {
		fmt.Println(err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set(sign.Header, sign.Sum(batch, []byte(key)))

	printResponse(http.DefaultClient.Do(req))

	// Без подписи сервер с ключом запрос отклоняет.
	printResponse(http.Post(srv.URL+"/updates/", "application/json", bytes.NewReader(batch)))

	// Output:
	// 200 OK {}
	// 400 Bad Request missing HashSHA256
}

// Значение возвращается текстом.
func ExampleHandler_Value() {
	srv := newExampleServer("")
	defer srv.Close()

	printResponse(http.Post(srv.URL+"/update/gauge/Alloc/12.5", "text/plain", nil))
	printResponse(http.Get(srv.URL + "/value/gauge/Alloc"))
	printResponse(http.Get(srv.URL + "/value/gauge/Unknown"))

	// Output:
	// 200 OK
	// 200 OK 12.5
	// 404 Not Found
}

// В запросе передаются имя и тип, в ответе к ним добавляется значение.
func ExampleHandler_ValueJSON() {
	srv := newExampleServer("")
	defer srv.Close()

	printResponse(http.Post(srv.URL+"/update/counter/PollCount/3", "text/plain", nil))
	printResponse(http.Post(srv.URL+"/value/", "application/json",
		strings.NewReader(`{"id":"PollCount","type":"counter"}`)))
	printResponse(http.Post(srv.URL+"/value/", "application/json",
		strings.NewReader(`{"id":"Unknown","type":"counter"}`)))

	// Output:
	// 200 OK
	// 200 OK {"id":"PollCount","type":"counter","delta":3}
	// 404 Not Found
}

// Страница содержит все метрики, отсортированные по имени.
func ExampleHandler_Index() {
	srv := newExampleServer("")
	defer srv.Close()

	printResponse(http.Post(srv.URL+"/update/gauge/Sys/2048", "text/plain", nil))
	printResponse(http.Post(srv.URL+"/update/gauge/Alloc/12.5", "text/plain", nil))

	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer resp.Body.Close()

	page, err := io.ReadAll(resp.Body)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(resp.Status, resp.Header.Get("Content-Type"))
	for line := range strings.Lines(string(page)) {
		if strings.Contains(line, "<li>") {
			fmt.Println(strings.TrimSpace(line))
		}
	}

	// Output:
	// 200 OK
	// 200 OK
	// 200 OK text/html; charset=utf-8
	// <li>Alloc: 12.5</li>
	// <li>Sys: 2048</li>
}

// Хранилище в памяти доступно всегда, поэтому ответ — 200.
func ExampleHandler_Ping() {
	srv := newExampleServer("")
	defer srv.Close()

	printResponse(http.Get(srv.URL + "/ping"))

	// Output:
	// 200 OK
}
