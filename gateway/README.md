# Gateway

HTTP-процесс в `gateway/main.go` получает адреса Auth и Ledger из окружения.
`internal/api` проверяет JWT, передаёт исходный токен и идентификатор запроса
в Ledger, затем переводит результат gRPC в HTTP и JSON.

[Локальный запуск и cURL](../README.md#локальный-запуск) · [OpenAPI](../api/openapi.yaml)
