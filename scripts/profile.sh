#!/usr/bin/env bash
# Снимает профиль памяти сервера под фиксированной нагрузкой.
# Использование: scripts/profile.sh profiles/base.pprof
#
# Сохраняется профиль allocs: в нём те же данные, что и в heap, но по умолчанию
# показываются все выделения памяти с начала работы (alloc_space). При одинаковом
# числе запросов два таких профиля можно сравнивать через -diff_base.
set -euo pipefail

if [[ $# -ne 1 ]]; then
	echo "использование: $0 <файл профиля>" >&2
	exit 2
fi

out=$1
addr=${PROFILE_ADDRESS:-127.0.0.1:18080}
pprof_addr=${PROFILE_PPROF_ADDRESS:-127.0.0.1:16060}
requests=${PROFILE_REQUESTS:-20000}
workers=10

root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/profile.XXXXXX")
pid=

cleanup() {
	if [[ -n $pid ]]; then
		kill "$pid" 2>/dev/null || true
		wait "$pid" 2>/dev/null || true
	fi
	rm -rf "$tmp"
}
trap cleanup EXIT

# Пакет, похожий на отчёт агента: метрики runtime, память, 8 ядер и счётчик.
batch() {
	local name i=0
	printf '['
	for name in Alloc BuckHashSys Frees GCCPUFraction GCSys HeapAlloc HeapIdle \
		HeapInuse HeapObjects HeapReleased HeapSys LastGC Lookups MCacheInuse \
		MCacheSys MSpanInuse MSpanSys Mallocs NextGC NumForcedGC NumGC OtherSys \
		PauseTotalNs StackInuse StackSys Sys TotalAlloc RandomValue TotalMemory \
		FreeMemory CPUutilization{1..8}; do
		i=$((i + 1))
		printf '{"id":"%s","type":"gauge","value":%d.5},' "$name" $((i * 123457))
	done
	printf '{"id":"PollCount","type":"counter","delta":5}]'
}

# load <название> <путь> [файл JSON]; без файла отправляется GET.
load() {
	local name=$1 path=$2 body=${3:-} args=()

	if [[ -n $body ]]; then
		gzip -c "$body" >"$body.gz"
		args=(-m POST -T application/json -H "Content-Encoding: gzip" -D "$body.gz")
	fi

	hey -n "$requests" -c "$workers" ${args[@]+"${args[@]}"} "http://$addr$path" >"$tmp/hey.txt"
	if ! grep -Eq "\[200\][[:space:]]+$requests responses" "$tmp/hey.txt"; then
		echo "нагрузка «$name»: не все ответы 200" >&2
		cat "$tmp/hey.txt" >&2
		exit 1
	fi
	echo "$name: $requests запросов"
}

batch >"$tmp/batch.json"
printf '{"id":"Alloc","type":"gauge","value":12.5}' >"$tmp/update.json"
printf '{"id":"Alloc","type":"gauge"}' >"$tmp/value.json"

# -trimpath убирает из профиля локальные пути к исходникам.
(cd "$root" && go build -trimpath -o "$tmp/server" ./cmd/server)

# env -i: переменные окружения приоритетнее флагов и могли бы изменить запуск.
env -i "$tmp/server" -a "$addr" -f= \
	--audit-file "$tmp/audit.log" --pprof-address "$pprof_addr" >"$tmp/server.log" 2>&1 &
pid=$!

ready=
for _ in {1..100}; do
	if ! kill -0 "$pid" 2>/dev/null; then
		break
	fi
	if curl -fs --noproxy '*' -o /dev/null "http://$addr/ping" &&
		curl -fs --noproxy '*' -o /dev/null "http://$pprof_addr/debug/pprof/"; then
		ready=1
		break
	fi
	sleep 0.1
done
if [[ -z $ready ]]; then
	echo "сервер не запустился" >&2
	cat "$tmp/server.log" >&2
	exit 1
fi

load "POST /updates/" /updates/ "$tmp/batch.json"
load "POST /update/" /update/ "$tmp/update.json"
load "POST /value/" /value/ "$tmp/value.json"
load "GET /" /

# Профиль отражает состояние на последнюю сборку мусора, поэтому сначала
# запускаем её через heap?gc=1: у allocs такого параметра нет.
curl -fs --noproxy '*' -o /dev/null "http://$pprof_addr/debug/pprof/heap?gc=1"
curl -fs --noproxy '*' -o "$tmp/profile" "http://$pprof_addr/debug/pprof/allocs"

mkdir -p "$(dirname "$out")"
mv "$tmp/profile" "$out"
echo "профиль сохранён: $out"
