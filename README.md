# homelab-collector

Минимальный версионированный read-only коллектор для HOMELAB-потока
PersonalOS.

Версия `0.2.0-poc.1` реализует две read-only команды:

```text
homelab-collector doctor --format json
homelab-collector collect --plan -
```

`doctor` возвращает один capability manifest в `stdout`. Она сообщает, какие
будущие read-only probes доступны, недоступны или требуют отдельного точного
разрешения. Она не запускает probes и не собирает факты машины.

`collect` принимает из `stdin` один канонический JSON-план C1 и возвращает один
bundle версии 3. План обязан связать точную версию и SHA-256 collector и
capability manifest. Команда допускает только четыре аппаратных наблюдения
через узкие ключи `sysctl` и четыре наблюдения программной среды через
`sw_vers` и `runtime.GOARCH`.

Реальный запуск требует отдельного разрешения на exact plan и private storage.
Обычные тесты используют только синтетические probe-результаты.

Граница PoC:

- macOS arm64, native execution;
- без серийных номеров, UUID/UDID, hostname, username, сетевых адресов,
  списка приложений и секретов;
- без сети, установки, `sudo`, permission prompts и системных изменений;
- `unavailable` не означает отсутствие компонента;
- `permission_required` не предоставляет полномочия.

Локальная сборка и проверка:

```text
go test ./...
go build -trimpath -buildvcs=false -o /tmp/homelab-collector ./cmd/homelab-collector
/tmp/homelab-collector doctor --format json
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
бинарного файла, архива и трёх collector-контрактов. Повторный запуск из одного
commit обязан давать идентичные бинарный файл, архив, manifest и checksums.
