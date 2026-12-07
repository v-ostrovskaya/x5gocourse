# Swagger

Swagger UI: http://localhost:8080/swagger/index.html

JSON: http://localhost:8080/swagger/doc.json

`swagger.json` is the canonical, checked-in Swagger 2.0 specification embedded by `swagger.go`. Update it together with the handlers and request/response models. `go test ./docs` checks the documented routes, response codes and fields expected by the HTTP contract. The Swagger UI files are embedded via `swaggo/files/v2`.

`go test ./internal/handler -run TestSwaggerMatchesActualRouterAndResponses` дополнительно сопоставляет спецификацию с реально зарегистрированными маршрутами chi и JSON-ответами. При несовпадении тест завершится ошибкой.
