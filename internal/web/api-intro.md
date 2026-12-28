# REST API

Every endpoint is under `http://<kiosk>/api/`. Requests and responses are JSON. Each kiosk also serves this reference as an OpenAPI 3 document at `http://<kiosk>/openapi.json`, for Postman, Swagger UI or a client generator.

## Authentication

Send the API token from **System → API token** in the web UI:

```
Authorization: Bearer <token>
```

The web UI itself uses a session cookie from `POST /api/login` or from single sign-on (see below). Requests with a session cookie that change something must send `Content-Type: application/json` (or the `X-Pikiosk` header for uploads); this blocks cross-site form posts.

Errors come back with a 4xx or 5xx status and `{"error": "message"}`.

```sh
TOKEN=...
curl -H "Authorization: Bearer $TOKEN" http://pikiosk.local/api/state
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"cameras","duration":60}' http://pikiosk.local/api/view
```
