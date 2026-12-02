# go-musthave-shortener-tpl

Шаблон репозитория для трека «Сервис сокращения URL».

## Начало работы

1. Склонируйте репозиторий в любую подходящую директорию на вашем компьютере.
2. В корне репозитория выполните команду `go mod init <name>` (где `<name>` — адрес вашего репозитория на GitHub без префикса `https://`) для создания модуля.

## Обновление шаблона

Чтобы иметь возможность получать обновления автотестов и других частей шаблона, выполните команду:

```
git remote add -m v2 template https://github.com/Yandex-Practicum/go-musthave-shortener-tpl.git
```

Для обновления кода автотестов выполните команду:

```
git fetch template && git checkout template/v2 .github
```

Затем добавьте полученные изменения в свой репозиторий.

## Запуск автотестов

Для успешного запуска автотестов называйте ветки `iter<number>`, где `<number>` — порядковый номер инкремента. Например, в ветке с названием `iter4` запустятся автотесты для инкрементов с первого по четвёртый.

При мёрже ветки с инкрементом в основную ветку `main` будут запускаться все автотесты.

Подробнее про локальный и автоматический запуск читайте в [README автотестов](https://github.com/Yandex-Practicum/go-autotests).

## Структура проекта

Приведённая в этом репозитории структура проекта является рекомендуемой, но не обязательной.

Это лишь пример организации кода, который поможет вам в реализации сервиса.

При необходимости можно вносить изменения в структуру проекта, использовать любые библиотеки и предпочитаемые структурные паттерны организации кода приложения, например:
- **DDD** (Domain-Driven Design)
- **Clean Architecture**
- **Hexagonal Architecture**
- **Layered Architecture**

## Бенчмарки и профилирование

Профиль показал, что `URLStorage.GetByUserID` создавал два слайса: коллекцию
вспомогательных структур для сортировки и результирующую коллекцию URL. После
перехода на один слайс с рассчитанной ёмкостью и типобезопасную
сортировку следующите показатели:

```text
До:     3786611 ns/op  3959066 B/op  23 allocs/op
После:  2802910 ns/op   565252 B/op   1 allocs/op
```

Результат сравнения профилей:

```text
$ pprof -top -diff_base=profiles/base.pprof profiles/result.pprof
File: repository.test
Type: alloc_space
Showing nodes accounting for -4.03GB, 84.25% of 4.78GB total
      flat  flat%   sum%        cum   cum%
   -4.03GB 84.25% 84.25%    -4.03GB 84.25%  github.com/GLEZH/linkshrtservice/internal/repository.(*URLStorage).GetByUserID
         0     0% 84.25%    -4.03GB 84.17%  github.com/GLEZH/linkshrtservice/internal/repository.BenchmarkURLStorage_GetByUserID
         0     0% 84.25%    -4.03GB 84.13%  testing.(*B).launch
         0     0% 84.25%    -4.03GB 84.19%  testing.(*B).runN
```

Отрицательное значение показывает сокращение суммарных аллокаций на 84%.
Текущее суммарное покрытие проекта тестами — 41,1%.

## HTTPS

HTTPS включается флагом `-s` или переменной окружения `ENABLE_HTTPS=true`:

```bash
go run ./cmd/shortener -s -b https://localhost:8080
ENABLE_HTTPS=true go run ./cmd/shortener -b https://localhost:8080
```

По умолчанию сервер работает по HTTP.

## gRPC

На том же адресе и порту доступны методы `ShortenURL`, `ExpandURL` и
`ListUserURLs` сервиса `shortener.ShortenerService`. HTTP и gRPC используют общие
настройки, хранилище, аудит и JWT. Флаг `-s` включает TLS для обоих протоколов.

Токен передаётся в metadata `authorization: Bearer <JWT>`. Если токена нет или он
некорректен, сервер создаёт нового пользователя и возвращает его токен в
заголовке ответа `authorization`, так же как HTTP выдаёт cookie `auth_token`.
Токены HTTP и gRPC взаимозаменяемы. Контракт, коды ошибок и пример Go-клиента
описаны в [api/README.md](api/README.md).

## Статистика сервиса

`GET /api/internal/stats` возвращает JSON с количеством сокращённых URL (`urls`)
и уникальных пользователей — владельцев ссылок (`users`). Учитываются все
сохранённые ссылки, включая помеченные удалёнными; пустой идентификатор владельца
не считается пользователем.

Доступ разрешён, если IP из заголовка `X-Real-IP` входит в подсеть `trusted_subnet`:

```bash
go run ./cmd/shortener -t 192.168.1.0/24
curl -H 'X-Real-IP: 192.168.1.10' http://localhost:8080/api/internal/stats
```

Подсеть также можно задать в JSON-конфигурации или через `TRUSTED_SUBNET`.
При пустой подсети, отсутствующем или некорректном `X-Real-IP`, а также IP вне
подсети сервер возвращает `403 Forbidden`.
