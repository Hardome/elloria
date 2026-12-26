# ELLORIA API на Go

Go-реализация [контракта ELLORIA API](../contracts/openapi.yaml). Использует
ту же схему PostgreSQL 18.6 и [переменные окружения](../docs/guides/api-configuration.md),
что и Fastify. Список маршрутов доступен в Swagger UI по адресу
`http://127.0.0.1:5000/documentation` в режимах `development` и `test`.

Swagger UI загружает общий контракт по адресу `/documentation/yaml`.

## Отличия от Fastify

Форма отправляет `POST /contacts` с типом `application/json`. Для других типов
Go возвращает `415`. Имя может содержать до 255 символов Unicode. Сервер
проверяет длину до удаления пробелов по краям. Тексты и порядок ошибок
валидации могут отличаться от Fastify.

Указывайте `PORT` и `RATE_LIMIT_MAX` целыми десятичными числами.
Интервал `RATE_LIMIT_TIME_WINDOW` должен быть положительным.

## Структура

- [main.go](main.go) запускает сервер и команду миграций.
- [internal/httpapi](internal/httpapi) содержит маршруты, валидацию и тесты HTTP.
- [internal/contacts](internal/contacts) хранит SQL-запросы к заявкам и формирует XLSX.
- [internal/postgres](internal/postgres) открывает пул подключений и применяет миграции.
- [internal/config](internal/config) загружает настройки окружения.

## Локальный запуск

Из каталога `app` запустите PostgreSQL командой
`docker compose up -d --wait database`. Перейдите в `api-golang`. Скопируйте
`.env.example` в `.env` и укажите локальное подключение и ключ выгрузки.
Переменные процесса имеют приоритет над `.env`.

```sh
go run . migrate
go run .
```

Команда `migrate` читает [миграции Fastify](../api/src/db/migrations)
и отмечает их в `drizzle.__drizzle_migrations`. Повторный запуск пропускает
применённые миграции. Запускайте один мигратор за раз, если используете обе
реализации, поскольку Fastify не использует блокировку Go.

Проверьте `GET /health/ready`. При стандартном порте текущий Web обращается
к Go-серверу через обычный прокси Next.js. Для параллельного запуска с Fastify
задайте разные порты и перед запуском Web укажите нужный `BACKEND_INTERNAL_URL`.

## Контейнер

Из каталога `app` соберите образ.

```sh
docker build -f api-golang/Dockerfile -t elloria-api-golang:local .
```

Образ запускает HTTP-сервер. Для запуска миграций передайте `migrate` после
имени образа. Настройте `DATABASE_URL` с адресом PostgreSQL, доступным
из контейнера. Для сервера также задайте `EXPORT_KEY`. Передавайте переменные
через локальный файл окружения Docker.

## Проверки

```sh
go build ./...
go vet ./...
go test ./...
```

Для интеграционных тестов задайте переменную процесса `TEST_DATABASE_URL`
с подключением к отдельному локальному PostgreSQL 18.6. Тесты создают и удаляют
временные БД, поэтому пользователю подключения нужны соответствующие права.
Для проверки запуска миграций в обеих реализациях установите зависимости
Fastify и задайте `TEST_DRIZZLE=1` перед `go test ./...`.
