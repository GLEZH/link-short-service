# api

Контракт gRPC описан в `shortener.proto` (`proto3`), Go-код использует Opaque API.
Сгенерированные `shortener.pb.go` и `shortener_grpc.pb.go` включены в репозиторий,
поэтому для обычной сборки сервера `protoc` не требуется.

Сервис `shortener.ShortenerService` предоставляет три метода:

| Метод | HTTP-аналог | Ответ |
| --- | --- | --- |
| `ShortenURL` | `POST /api/shorten` | Сокращённый URL в `result` |
| `ExpandURL` | `GET /<id>` | Исходный URL в `result` |
| `ListUserURLs` | `GET /api/user/urls` | Список ссылок текущего пользователя в `url` |

Метод `ListUserURLs` принимает собственное пустое сообщение `ListUserURLsRequest`.
В него можно добавлять параметры фильтрации или пагинации, сохраняя тип запроса.

HTTP и gRPC работают на одном адресе и порту. Вызовы gRPC обслуживаются по HTTP/2,
в том числе без TLS. Флаг `-s` / `ENABLE_HTTPS=true` включает TLS для обоих
протоколов. Адрес, база коротких ссылок, хранилище, JWT-секрет, аудит и порядок
завершения работы общие. После завершения HTTP-сервера внутренние ресурсы gRPC
освобождаются через `GracefulStop`.

### Генерация Go-кода

Используются `protoc` 36.2, `protoc-gen-go` 1.36.12 и `protoc-gen-go-grpc` 1.6.2.
Компилятор и оба плагина должны находиться в `PATH`:

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
go generate ./api
```

Команда генерации включает `--go_opt=default_api_level=API_OPAQUE`.
Сообщения создаются через билдеры, поля читаются через геттеры и изменяются
через сеттеры:

```go
request := pb.URLShortenRequest_builder{Url: "https://example.com"}.Build()
response := pb.URLShortenResponse_builder{Result: result}.Build()
originalURL := request.GetUrl()
listRequest := pb.ListUserURLsRequest_builder{}.Build()
```

Подробнее: [Opaque API в Go Protobuf](https://go.dev/blog/protobuf-opaque).
