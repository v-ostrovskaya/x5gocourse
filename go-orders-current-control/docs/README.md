# Swagger

Swagger UI: http://localhost:8080/swagger/index.html

JSON: http://localhost:8080/swagger/doc.json

Для обновления документации по аннотациям:

```bash
go run github.com/swaggo/swag/cmd/swag@v1.16.4 init -g main.go -d cmd/api,internal/handler,internal/order --parseInternal -o docs --outputTypes json
```

Статические файлы Swagger UI встроены в приложение через `swaggo/files/v2`.
