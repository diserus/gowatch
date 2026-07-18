# GoWatch — система мониторинга и алертинга Go-сервисов

Pull-мониторинг (как Prometheus), хранение временных рядов в PostgreSQL, проверка правил
алертинга с уведомлениями по email. Веб-дашборд на React с графиками.


### 3 способа мониторинга

| Тип таргета | Конфиг | Что собирает |
|-------------|--------|-------------|
| `http` | `url: http://service:8080/metrics` | Любые метрики с `/metrics` |
| `process` | `type: process, pid: 42, proc_path: /host-proc` | CPU, RSS, VSize, потоки, FD, IO |
| `host` | `type: host, proc_path: /proc` | CPU хоста, RAM, Load Average |

## Быстрый старт

```bash
# 1. Клонировать
git clone https://github.com/diser/gowatch.git
cd gowatch

# 2. Создать конфиг (из шаблона)
cp configs/config.example.yaml configs/config.yaml

# 3. Настроить SMTP пароль в configs/config.yaml (опционально)
#    Без пароля алерты будут писаться в логи сервера

# 4. Запустить все сервисы
docker compose up --build

# 5. Открыть дашборд
# http://localhost:9090
```
## Тестирование

```bash
# Unit-тесты (31 тест, race detector)
go test -race ./...

# Нагрузочные тесты (требуют hey)
go install github.com/rakyll/hey@latest
./loadtest.sh              # тест demo-app
./loadtest-server.sh       # тест API сервера
```

## API

| Метод | Путь | Описание |
|-------|------|----------|
| GET | `/api/targets` | Список таргетов со статусом |
| GET | `/api/metrics/latest?name=X&instance=Y` | Последнее значение метрики |
| GET | `/api/metrics/range?name=X&from=...&to=...&step=...` | Временной ряд |
| GET | `/api/metrics/range?query=rate(...)` | Rate-запрос |
| GET | `/api/alerts/active` | Активные алерты |
| GET | `/api/alerts/history?rule_id=X` | История срабатываний |
| GET | `/api/alerts/rules` | Все правила |
| POST | `/api/alerts/rules` | Создать правило |
| DELETE | `/api/alerts/rules/{id}` | Удалить правило |
| GET | `/api/health` | Метрики здоровья сервера |
| GET | `/metrics` | Метрики сервера в текстовом формате |

## Как подключить своё Go-приложение

```go
import "github.com/diser/gowatch/pkg/exporter"

func main() {
    reg := exporter.NewRegistry()
    defer reg.Close()
    reg.RegisterDefaultGoMetrics()    // авто-метрики: goroutines, heap, GC

    // свои метрики
    counter := reg.NewCounter("my_metric_total", "status")
    gauge   := reg.NewGauge("my_gauge")

    mux := http.NewServeMux()
    mux.Handle("/metrics", reg.Handler())

    // HTTP middleware (автоматически считает http_requests_total, duration)
    mux.Handle("/api/hello", reg.InstrumentHandler("/api/hello", handler))

    http.ListenAndServe(":8080", mux)
}
```

И добавить таргет в `configs/config.yaml`:
```yaml
scrape:
  targets:
    - name: my-app
      url: http://my-app:8080/metrics
```

## Требования

- Docker + Docker Compose
- Go 1.25 
- Node.js 20 

## Лицензия

MIT
