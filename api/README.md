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

### Авторизация

Авторизация работает так же, как cookie `auth_token` в HTTP. JWT передаётся в
metadata `authorization` в виде `Bearer <JWT>` или просто `<JWT>`.

- Если токена нет, он просрочен или некорректен, сервер регистрирует нового
  пользователя и возвращает его токен в заголовке ответа `authorization`
  (`Bearer <JWT>`). Этот токен нужно передавать в следующих вызовах.
- Если токен подписан верно, но не содержит пользователя, сервер отвечает
  `Unauthenticated` (в HTTP это `401`).

HTTP-cookie и gRPC-токен взаимозаменяемы: чтобы работать со ссылками одного
пользователя через оба протокола, передавайте один и тот же JWT.

Пример вызова Go-клиента:

```go
conn, err := grpc.NewClient("localhost:8080",
    grpc.WithTransportCredentials(insecure.NewCredentials()))
if err != nil {
    return err
}
defer conn.Close()
client := pb.NewShortenerServiceClient(conn)
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()

// Первый вызов без токена: сервер выдаст токен нового пользователя
var header metadata.MD
response, err := client.ShortenURL(ctx,
    &pb.URLShortenRequest{Url: "https://example.com"}, grpc.Header(&header))
if err != nil {
    return err
}
token := header.Get("authorization")[0]

// Следующие вызовы от имени того же пользователя
ctx = metadata.AppendToOutgoingContext(ctx, "authorization", token)
urls, err := client.ListUserURLs(ctx, &emptypb.Empty{})
```

Пакет `pb` импортируется как `github.com/GLEZH/linkshrtservice/api`.
При TLS используйте `credentials.NewTLS` с доверенным сертификатом сервера
вместо `insecure.NewCredentials`.

### Ошибки

| Ситуация | gRPC-код |
| --- | --- |
| Пустой URL или ID | `InvalidArgument` |
| Ссылка отсутствует или удалена | `NotFound` |
| URL уже сокращён | `AlreadyExists` |
| Токен без пользователя | `Unauthenticated` |
| Отмена / истёкший дедлайн | `Canceled` / `DeadlineExceeded` |
| Ошибка хранилища | `Internal` |

При `AlreadyExists` существующий короткий URL возвращается в details статуса
как `URLShortenResponse`. Пустой список ссылок — успешный ответ с пустым `url`.
Успешные сокращения и раскрытия отправляют те же события аудита, что и HTTP.

### Генерация кода

Использованные версии: `protoc` 3.21.12, `protoc-gen-go` 1.36.12 и
`protoc-gen-go-grpc` 1.6.2. Подойдёт любой `protoc` с поддержкой `proto3`.

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
go generate ./api
```

`protoc` и оба плагина должны находиться в `PATH`.

Документация: [gRPC для Go](https://grpc.io/docs/languages/go/),
[совместное обслуживание HTTP и gRPC](https://pkg.go.dev/google.golang.org/grpc#Server.ServeHTTP).
