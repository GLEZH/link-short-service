# api

Контракт gRPC описан в `shortener.proto` (`proto3`).
Сгенерированные `shortener.pb.go` и `shortener_grpc.pb.go` включены в репозиторий,
поэтому для обычной сборки сервера `protoc` не требуется.

Сервис `shortener.ShortenerService` предоставляет три метода:

| Метод | HTTP-аналог | Ответ |
| --- | --- | --- |
| `ShortenURL` | `POST /api/shorten` | Сокращённый URL в `result` |
| `ExpandURL` | `GET /<id>` | Исходный URL в `result` |
| `ListUserURLs` | `GET /api/user/urls` | Список ссылок текущего пользователя в `url` |

HTTP и gRPC работают на одном адресе и порту. Вызовы gRPC обслуживаются по HTTP/2,
в том числе без TLS. Флаг `-s` / `ENABLE_HTTPS=true` включает TLS для обоих
протоколов. Адрес, база коротких ссылок, хранилище, JWT-секрет, аудит и порядок
завершения работы общие.