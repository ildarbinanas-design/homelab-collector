# homelab-collector: правила работы

- Этот репозиторий реализует детерминированный внешний CLI для PersonalOS.
- Текущий scope включает `HOMELAB-COLLECTOR-DOCTOR-C1`, ограниченный
  `HOMELAB-FIRST-BOUNDED-COLLECTION-C1` и детерминированную упаковку.
- `doctor` остаётся read-only: без private data, сети, запросов полномочий,
  установки, `sudo` и изменений системы.
- Контракт capability manifest хранится в `contracts/` и привязан к точному
  SHA-256 исходного контракта PersonalOS.
- Новые зависимости, probes и команды не добавляются без отдельной границы.
- `collect --plan -` принимает только канонический план C1, использует узкие
  read-only `sysctl`/`sw_vers` probes и не читает идентификаторы машины.
- Release-команда создаёт только macOS arm64 archive, manifest и checksums с
  фиксированными метаданными; генерируемые assets не входят в Git.
- После изменений обязательны `go test ./...`, проверка diff и отдельный
  локальный commit. Push и создание remote требуют отдельного разрешения.
