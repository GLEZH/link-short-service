# internal/config

В этом пакете хранятся конфигурации приложения.

Загрузку конфигурации можно реализовать из различных источников, например: файлов, переменных окружения, баз данных и других.

HTTP и gRPC используют одну конфигурацию: `server_address` (`-a`,
`SERVER_ADDRESS`) задаёт общий адрес, а `enable_https` (`-s`, `ENABLE_HTTPS`)
включает TLS для обоих протоколов. Также общими являются `base_url`, хранилище,
JWT-секрет и настройки аудита. `trusted_subnet` ограничивает доступ к HTTP-методу
статистики.

Все настройки можно задать в JSON-файле:

```json
{
    "server_address": "localhost:8080",
    "base_url": "http://localhost:8080",
    "file_storage_path": "/tmp/urls.json",
    "database_dsn": "",
    "auth_secret": "shortener-auth-secret",
    "audit_file": "",
    "audit_url": "",
    "enable_https": false,
    "trusted_subnet": ""
}
```

Путь задаётся флагом `-c` / `-config` или переменной окружения `CONFIG`:

```bash
go run ./cmd/shortener -c config.json
go run ./cmd/shortener -config=config.json -a localhost:9000
CONFIG=config.json go run ./cmd/shortener
```

Доверенная подсеть для `GET /api/internal/stats` задаётся строкой CIDR в
`trusted_subnet`, флагом `-t` или переменной окружения `TRUSTED_SUBNET`.
Приоритет настроек: переменные окружения, флаги, JSON-файл, значения по умолчанию.
Некорректный CIDR вызывает ошибку конфигурации при запуске.

```bash
go run ./cmd/shortener -t 192.168.1.0/24
TRUSTED_SUBNET=2001:db8::/32 go run ./cmd/shortener
```
