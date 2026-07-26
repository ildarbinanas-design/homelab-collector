# homelab-collector

Минимальный версионированный read-only коллектор для HOMELAB-потока
PersonalOS.

Текущий первый результат — `HOMELAB-COLLECTOR-DOCTOR-C1`:

```text
homelab-collector doctor --format json
```

Команда возвращает один capability manifest в `stdout`. Она сообщает, какие
будущие read-only probes доступны, недоступны или требуют отдельного точного
разрешения. Она не запускает эти probes и не собирает факты машины.

Граница PoC:

- macOS arm64, native execution;
- без private data, серийных номеров, hostname и сетевых адресов;
- без сети, установки, `sudo`, permission prompts и системных изменений;
- `unavailable` не означает отсутствие компонента;
- `permission_required` не предоставляет полномочия.

Локальная сборка и проверка:

```text
go test ./...
go build -trimpath -buildvcs=false -o bin/homelab-collector ./cmd/homelab-collector
bin/homelab-collector doctor --format json
```

Сторонних зависимостей нет. Remote, release и установка as code не входят в
этот PoC.
