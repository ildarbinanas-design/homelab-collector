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

Сторонних зависимостей нет.

## Детерминированный release

Точная release-команда собирает только `darwin/arm64` с отключённым CGO и
создаёт archive, manifest и checksums без установки программы:

```text
go run ./cmd/release-package \
  --source-commit <40-символьный Git commit> \
  --output-dir <пустой каталог>
```

Manifest связывает версию, source commit, Go version, build flags, SHA-256
бинарного файла, архива и capability-контракта. Повторный запуск из одного
commit обязан давать идентичные бинарный файл и архив.
