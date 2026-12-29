# go-musthave-metrics-tpl

Шаблон репозитория для трека «Сервер сбора метрик и алертинга».

## Начало работы

1. Склонируйте репозиторий в любую подходящую директорию на вашем компьютере.
2. В корне репозитория выполните команду `go mod init <name>` (где `<name>` — адрес вашего репозитория на GitHub без префикса `https://`) для создания модуля.

## Обновление шаблона

Чтобы иметь возможность получать обновления автотестов и других частей шаблона, выполните команду:

```
git remote add -m v2 template https://github.com/Yandex-Practicum/go-musthave-metrics-tpl.git
```

Для обновления кода автотестов выполните команду:

```
git fetch template && git checkout template/v2 .github
```

Затем добавьте полученные изменения в свой репозиторий.

## Запуск автотестов

Для успешного запуска автотестов называйте ветки `iter<number>`, где `<number>` — порядковый номер инкремента. Например, в ветке с названием `iter4` запустятся автотесты для инкрементов с первого по четвёртый.

При мёрже ветки с инкрементом в основную ветку `main` будут запускаться все автотесты.

Подробнее про локальный и автоматический запуск читайте в [README автотестов](https://github.com/Yandex-Practicum/go-autotests).

## Структура проекта

Приведённая в этом репозитории структура проекта является рекомендуемой, но не обязательной.

Это лишь пример организации кода, который поможет вам в реализации сервиса.

При необходимости можно вносить изменения в структуру проекта, использовать любые библиотеки и предпочитаемые структурные паттерны организации кода приложения, например:
- **DDD** (Domain-Driven Design)
- **Clean Architecture**
- **Hexagonal Architecture**
- **Layered Architecture**

## Оптимизация памяти

Под одинаковой нагрузкой (80 000 запросов: по 20 000 на `/updates/`, `/update/`, `/value/` и `/`) сервер выделяет на 76% меньше памяти: 1344 МБ вместо 5580 МБ.

Что изменено:

- распаковщики gzip берутся из пула, а не создаются на каждый запрос (`internal/compress`);
- тела запросов читаются в буферы из пула (`internal/bufpool`);
- у списка метрик в пакете и `map` в `Collapse` и `uniqueNames` сразу задаётся размер.

Память на сжатие ответов сократилась без правок в нём самом: сборщик мусора реже очищает пул `gzip.Writer`.

Все бенчмарки и разбор исправлений — в [отчёте](profiles/README.md).

| Бенчмарк | Память на операцию | Аллокаций | Время |
|---|---|---|---|
| `Router/Updates` | 23,7 → 11,5 КБ | 163 → 142 | 11,5 → 8,5 мкс |
| `Router/UpdatesGzip` | 114,6 → 17,9 КБ | 176 → 148 | 24,8 → 14,3 мкс |
| `Router/UpdatesGzipSigned` | 127,2 → 20,8 КБ | 204 → 171 | 27,7 → 15,9 мкс |
| `Router/UpdateJSONGzipSigned` | 68,9 → 4,2 КБ | 53 → 45 | 8,5 → 3,9 мкс |
| `MemStorageUpdateBatch` | 3,7 → 2,1 КБ | 11 → 6 | 2,3 → 1,5 мкс |

Как повторить (нужны `hey` и `curl`):

```
go test -run '^$' -bench . ./internal/...
scripts/profile.sh profiles/result.pprof
go tool pprof -top -diff_base=profiles/base.pprof profiles/result.pprof
```

Скрипт сохраняет профиль `allocs`, поэтому сравнивается вся выделенная память (`alloc_space`), а не удерживаемая в момент замера. Вывод последней команды:

```
File: server
Type: alloc_space
Time: 2026-12-28 15:41:48 +05
Showing nodes accounting for -4206.77MB, 75.40% of 5579.58MB total
Dropped 202 nodes (cum <= 27.90MB)
      flat  flat%   sum%        cum   cum%
-1859.93MB 33.33% 33.33% -1859.93MB 33.33%  compress/flate.(*dictDecoder).init (inline)
 -761.56MB 13.65% 46.98% -1396.26MB 25.02%  compress/flate.NewWriter (inline)
 -464.77MB  8.33% 55.31% -2324.70MB 41.66%  compress/flate.NewReader
 -401.90MB  7.20% 62.52%  -634.70MB 11.38%  compress/flate.(*compressor).init
 -261.50MB  4.69% 67.20%  -261.50MB  4.69%  bufio.NewReaderSize (inline)
 -225.79MB  4.05% 71.25%  -225.79MB  4.05%  compress/flate.newDeflateFast (inline)
 -132.34MB  2.37% 73.62%  -129.84MB  2.33%  github.com/Kusaykin/go-telemetry/internal/model.easyjson75418705DecodeGithubComKusaykinGoTelemetryInternalModel
 -109.63MB  1.96% 75.59%  -109.63MB  1.96%  io.ReadAll
   65.20MB  1.17% 74.42%  -153.75MB  2.76%  github.com/Kusaykin/go-telemetry/internal/handler.decodeMetrics (inline)
  -41.03MB  0.74% 75.15% -2635.87MB 47.24%  compress/gzip.NewReader (inline)
  -35.53MB  0.64% 75.79%   -35.53MB  0.64%  github.com/Kusaykin/go-telemetry/internal/handler.uniqueNames (inline)
      14MB  0.25% 75.54%    29.01MB  0.52%  net/http.readRequest
    4.50MB 0.081% 75.46%  -126.34MB  2.26%  github.com/mailru/easyjson.Unmarshal (inline)
       3MB 0.054% 75.40%       27MB  0.48%  net/http.(*conn).readRequest
    2.50MB 0.045% 75.36% -4258.81MB 76.33%  github.com/Kusaykin/go-telemetry/internal/handler.NewRouter.Logging.func5.1
    1.50MB 0.027% 75.33% -1060.29MB 19.00%  github.com/Kusaykin/go-telemetry/internal/handler.writeJSON
   -1.50MB 0.027% 75.36% -4256.80MB 76.29%  github.com/Kusaykin/go-telemetry/internal/middleware.Gzip.func1
   -1.50MB 0.027% 75.39% -4233.34MB 75.87%  net/http.(*conn).serve
   -0.50MB 0.009% 75.40%  -522.55MB  9.37%  github.com/Kusaykin/go-telemetry/internal/handler.(*Handler).UpdateJSON
         0     0% 75.40%  -261.50MB  4.69%  bufio.NewReader (inline)
         0     0% 75.40% -2586.71MB 46.36%  compress/gzip.(*Reader).Reset
         0     0% 75.40% -2323.20MB 41.64%  compress/gzip.(*Reader).readHeader
         0     0% 75.40% -1396.26MB 25.02%  compress/gzip.(*Writer).Write
         0     0% 75.40%  -546.59MB  9.80%  github.com/Kusaykin/go-telemetry/internal/handler.(*Handler).Updates
         0     0% 75.40%  -553.25MB  9.92%  github.com/Kusaykin/go-telemetry/internal/handler.(*Handler).ValueJSON
         0     0% 75.40%  -234.46MB  4.20%  github.com/Kusaykin/go-telemetry/internal/handler.decodeBody
         0     0% 75.40% -1396.26MB 25.02%  github.com/Kusaykin/go-telemetry/internal/middleware.(*gzipResponseWriter).Write
         0     0% 75.40%  -129.84MB  2.33%  github.com/Kusaykin/go-telemetry/internal/model.(*MetricsList).UnmarshalEasyJSON
         0     0% 75.40% -1069.13MB 19.16%  github.com/go-chi/chi/v5.(*ChainHandler).ServeHTTP
         0     0% 75.40%  -554.25MB  9.93%  github.com/go-chi/chi/v5.(*Mux).Mount.func1
         0     0% 75.40% -4255.31MB 76.27%  github.com/go-chi/chi/v5.(*Mux).ServeHTTP
         0     0% 75.40% -1624.56MB 29.12%  github.com/go-chi/chi/v5.(*Mux).routeHTTP
         0     0% 75.40% -4255.31MB 76.27%  main.run.(*inflight).wrap.func5
         0     0% 75.40% -4255.31MB 76.27%  net/http.HandlerFunc.ServeHTTP
         0     0% 75.40% -4255.31MB 76.27%  net/http.serverHandler.ServeHTTP
```
