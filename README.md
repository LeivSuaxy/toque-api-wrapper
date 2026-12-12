# toque-api-provider

API en Go para recolectar, cachear y servir tasas de cambio por plataforma (ElToque y QvaPay). Mantiene la API v1 existente y añade `/v2/rates`, que agrupa las tasas por plataforma y permite filtrarlas. Incluye autenticación por api key + secret, rate limit por key, trazabilidad de consumo y un panel de administración renderizado con Go.

## Características

- Recolección automática de ElToque cada 5 minutos (configurable).
- Recolección automática de QvaPay P2P (`/p2p/averages`) cada 5 minutos (configurable).
- Persistencia SQLite (WAL) con retención de tasas y logs.
- `GET /v1/rates` con `fixed=true` (mediana de los últimos 25) o `fixed=false` (último registro).
- `GET /v1/rates?date_from=...&date_to=...` para consultar la serie histórica por rango de fechas.
- `GET /v2/rates` con tasas agrupadas por plataforma (`eltoque`, `qvapay`, ...) y filtro `filter`.
- `GET /v2/platforms` para descubrir plataformas habilitadas, disponibilidad y códigos de moneda.
- Autenticación con `X-API-Key` + `X-API-Secret`.
- Rate limit por api key (RPM configurable por key).
- Registro de cada llamada autenticada: bytes de request/response, status, duración, IP y user agent.
- Registro separado de intentos de autenticación fallidos.
- Panel admin con login, creación/revocación/rotación de keys y consumo 24h/7d/30d.
- Vista de diagnóstico con tasas v1/v2, errores de sincronización por plataforma, peticiones API y fallos de autenticación; refresco automático cada 30s y recolección manual.
- HTML/CSS/JS embebidos con `//go:embed`; sin Node ni CDN.
- Sin framework web; solo `net/http` + `modernc.org/sqlite`.

## Requisitos

- Go 1.27+

## Instalación

```bash
go mod tidy
```

## Configuración

```bash
cp .env.example .env
```

Edita `.env`. Variables principales:

| Variable | Default | Descripción |
|---|---|---|
| `ELTOQUE_API_KEY` | — (req.) | Bearer token de ElToque |
| `ELTOQUE_BASE_URL` | `https://tasas.eltoque.com/v1/trmi` | Endpoint de ElToque |
| `QVAPAY_ENABLED` | auto | Si está vacío, QvaPay se habilita cuando hay `QVAPAY_APP_ID` + `QVAPAY_APP_SECRET`. `true` permite habilitarlo sin credenciales usando el endpoint público. |
| `QVAPAY_APP_ID` | — | App ID de QvaPay. |
| `QVAPAY_APP_SECRET` | — | App Secret de QvaPay. No se registra en logs. |
| `QVAPAY_BASE_URL` | `https://api.qvapay.com` | Base URL de la API de QvaPay. |
| `QVAPAY_FETCH_INTERVAL` | `FETCH_INTERVAL` | Intervalo específico del collector de QvaPay. |
| `PORT` | `8080` | Puerto de escucha HTTP |
| `HTTP_ADDR` | `:8080` | Dirección HTTP (tiene prioridad sobre `PORT`) |
| `DATABASE_PATH` | `./data/toque.db` | Ruta SQLite |
| `FETCH_INTERVAL` | `5m` | Intervalo del collector |
| `SAMPLE_SIZE` | `25` | Registros para la mediana |
| `RETENTION` | `720h` | Retención de tasas (30 días) |
| `REQUEST_LOG_RETENTION` | `2160h` | Retención de `api_requests` (90 días) |
| `AUTH_FAILURE_RETENTION` | `720h` | Retención de fallos de auth |
| `SUPERADMIN_USERNAME` | — (req.) | Usuario del panel |
| `SUPERADMIN_PASSWORD` | — | Contraseña en claro (opción A) |
| `SUPERADMIN_PASSWORD_HASH` | — | SHA-256 hex de la contraseña (opción B, recomendada) |
| `SESSION_SECRET` | random | Firma HMAC de la cookie de sesión |
| `API_SECRET_PEPPER` | — (req.) | Pepper para hashear los api secrets |
| `ADMIN_SESSION_TTL` | `12h` | Duración de la sesión admin |
| `COOKIE_SECURE` | `true` | Cookie solo HTTPS (pon `false` en local) |
| `RATE_LIMIT_PER_MINUTE` | `60` | RPM por defecto para nuevas keys |
| `RATE_LIMIT_BURST` | `60` | Burst global; se limita al RPM de cada key |
| `LOGIN_RATE_LIMIT_PER_MINUTE` | `5` | Intentos de login por IP |
| `TRUST_PROXY_HEADERS` | `false` | Usar `X-Forwarded-For` detrás de proxy |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

### Contraseña del superadmin con SHA-256

El servicio usa `SUPERADMIN_PASSWORD_HASH` si está definido; si no, `SUPERADMIN_PASSWORD`.

```bash
# Linux
printf '%s' 'TU_PASSWORD' | sha256sum | cut -d' ' -f1

# macOS
printf '%s' 'TU_PASSWORD' | shasum -a 256 | cut -d' ' -f1
```

```env
SUPERADMIN_USERNAME=admin
SUPERADMIN_PASSWORD_HASH=<hash_hex>
```

No uses `echo` (añade un salto de línea y cambia el hash). Usa `printf '%s'`.

## Ejecutar

```bash
go run ./cmd/api
```

- Panel: http://localhost:8080/admin
- Health: http://localhost:8080/healthz

## API

### Headers obligatorios

```http
X-API-Key: tk_live_...
X-API-Secret: ...
```

### `GET /v1/rates`

| Query | Default | Descripción |
|---|---|---|
| `fixed` | `true` | `true`: mediana de los últimos `SAMPLE_SIZE`; `false`: último registro. Se ignora cuando hay rango de fechas. |
| `currency` | todas | Filtro por código (`USD`, `ECU`, `MLC`, `TRX`, `USDT_TRC20`, `BTC`, ...) |
| `date_from` | — | Inicio del rango en formato `YYYY-MM-DD` (`America/Havana`). Si se omite, sin límite inferior. |
| `date_to` | — | Fin del rango inclusivo en formato `YYYY-MM-DD` (`America/Havana`). Si se omite, sin límite superior. |
| `limit` | `1000` | Máximo de puntos por moneda en modo serie. Rango válido: `1`–`10000`. |

Sin `date_from` ni `date_to` se devuelve el modo agregado:

```bash
curl -H "X-API-Key: $KEY" -H "X-API-Secret: $SECRET" \
  'http://localhost:8080/v1/rates'

curl -H "X-API-Key: $KEY" -H "X-API-Secret: $SECRET" \
  'http://localhost:8080/v1/rates?fixed=false&currency=USD'
```

```json
{
  "mode": "aggregate",
  "fixed": true,
  "sample_size": 25,
  "generated_at": "2026-11-08T15:30:00Z",
  "data": [
    {
      "currency_code": "USD",
      "rate": 920,
      "records_used": 5,
      "source_date": "2026-11-08 09:20:00",
      "min": 900,
      "max": 940,
      "latest_rate": 940
    }
  ]
}
```

Con `date_from` y/o `date_to` se devuelve la serie histórica de todos los registros almacenados en el rango, del más reciente al más antiguo:

```bash
curl -H "X-API-Key: $KEY" -H "X-API-Secret: $SECRET" \
  'http://localhost:8080/v1/rates?date_from=2026-11-01&date_to=2026-11-08&currency=USD&limit=500'

curl -H "X-API-Key: $KEY" -H "X-API-Secret: $SECRET" \
  'http://localhost:8080/v1/rates?date_from=2026-11-08'
```

```json
{
  "mode": "series",
  "date_from": "2026-11-01",
  "date_to": "2026-11-08",
  "limit": 500,
  "generated_at": "2026-11-08T15:30:00Z",
  "data": [
    {
      "currency_code": "USD",
      "truncated": false,
      "points": [
        {
          "rate": 930,
          "source_date": "2026-11-08 08:45:00",
          "source_ts": 1762613105
        }
      ]
    }
  ]
}
```

`truncated` indica que la moneda superó `limit` y se devolvieron solo los puntos más recientes. Las fechas se interpretan en `America/Havana` y `date_to` incluye el día completo.

Errores: `401` sin credenciales válidas, `429` rate limit, `400` `fixed` inválido, `400` `invalid_date`/`invalid_date_range`/`invalid_limit`, `404` moneda desconocida o sin datos en el rango, `503` sin datos.

### `GET /v2/rates`

Conserva los mismos parámetros que `/v1/rates` y añade `filter` para elegir plataformas:

| Query | Default | Descripción |
|---|---|---|
| `fixed` | `true` | `true`: mediana de las últimas `SAMPLE_SIZE` muestras por plataforma/moneda; `false`: última muestra. Se ignora con rango de fechas. |
| `currency` | todas | Código nativo de cada plataforma (`USD`, `BANK_CUP`, `BANK_MLC`, `ZELLE`, ...). |
| `filter` | todas las habilitadas | Plataformas: `eltoque`, `qvapay`. Acepta `filter=eltoque,qvapay`, `filter=all` o parámetros repetidos. |
| `date_from` / `date_to` | — | `YYYY-MM-DD` en `America/Havana`; `date_to` inclusivo. |
| `limit` | `1000` | Puntos por plataforma/moneda en modo serie; rango `1`–`10000`. |

Sin fechas devuelve el agregado:

```bash
curl -H "X-API-Key: $KEY" -H "X-API-Secret: $SECRET" \
  'http://localhost:8080/v2/rates'

curl -H "X-API-Key: $KEY" -H "X-API-Secret: $SECRET" \
  'http://localhost:8080/v2/rates?filter=qvapay&currency=BANK_CUP&fixed=false'
```

```json
{
  "mode": "aggregate",
  "fixed": true,
  "sample_size": 25,
  "generated_at": "2026-12-12T00:20:00Z",
  "filter": ["eltoque", "qvapay"],
  "data": {
    "eltoque": {
      "platform": "eltoque",
      "last_collected_at": "2026-12-12T00:15:00Z",
      "rates": {
        "USD": {
          "currency_code": "USD",
          "rate": 920,
          "records_used": 25,
          "source_date": "2026-12-12T00:10:00Z",
          "source_ts": 1765498200,
          "min": 900,
          "max": 940,
          "latest_rate": 940
        }
      }
    },
    "qvapay": {
      "platform": "qvapay",
      "last_collected_at": "2026-12-12T00:15:31Z",
      "rates": {
        "BANK_CUP": {
          "currency_code": "BANK_CUP",
          "rate": 1115,
          "records_used": 25,
          "source_date": "2026-12-12T00:15:31Z",
          "source_ts": 1765498531,
          "min": 1105,
          "max": 1120,
          "latest_rate": 1115,
          "metadata": {
            "name": "CUP",
            "average": 1116.1261,
            "average_buy": 1110.2,
            "average_sell": 1118.3,
            "median": 1115,
            "median_buy": 1110,
            "median_sell": 1118,
            "count": 548,
            "count_buy": 200,
            "count_sell": 348,
            "window_hours": 24,
            "updated_at": "2026-12-12T00:15:31.367Z"
          }
        }
      }
    }
  }
}
```

Con `date_from` y/o `date_to` devuelve la serie por plataforma/moneda:

```json
{
  "mode": "series",
  "date_from": "2026-12-01",
  "date_to": "2026-12-12",
  "limit": 1000,
  "generated_at": "2026-12-12T00:20:00Z",
  "filter": ["eltoque", "qvapay"],
  "data": {
    "eltoque": {
      "platform": "eltoque",
      "last_collected_at": "2026-12-12T00:15:00Z",
      "rates": {
        "USD": {
          "currency_code": "USD",
          "truncated": false,
          "points": [
            {
              "rate": 930,
              "source_date": "2026-12-11T23:55:00Z",
              "source_ts": 1765497300
            }
          ]
        }
      }
    },
    "qvapay": {
      "platform": "qvapay",
      "last_collected_at": "2026-12-12T00:15:31Z",
      "rates": {
        "BANK_CUP": {
          "currency_code": "BANK_CUP",
          "truncated": false,
          "points": [
            {
              "rate": 1115,
              "source_date": "2026-12-12T00:15:31Z",
              "source_ts": 1765498531
            }
          ]
        }
      }
    }
  }
}
```

Notas:

- Cada plataforma conserva sus **códigos nativos**. QvaPay usa `BANK_CUP`, `BANK_MLC`, `ZELLE`, etc.; ElToque usa `USD`, `ECU`, `MLC`, etc. No se normalizan entre plataformas porque representan instrumentos distintos.
- `data` incluye solo las plataformas con al menos una tasa que coincida con `currency`; si ninguna coincide, se devuelve `404`. `filter` refleja las plataformas solicitadas.
- `metadata` de QvaPay incluye `name`, `average`, `average_buy`, `average_sell`, `median`, `median_buy`, `median_sell`, `count`, `count_buy`, `count_sell`, `window_hours` y `updated_at`.
- La tasa principal de QvaPay es `median` (con fallback a `average`). `fixed=true` calcula la mediana de las últimas `SAMPLE_SIZE` muestras; `metadata` siempre refleja la última muestra.
- Las tasas de v2 se redondean a 4 decimales y `source_date` usa RFC3339 UTC. Las fechas de consulta siguen siendo `America/Havana`.
- El histórico de QvaPay empieza en la primera recolección; `/p2p/averages` no permite backfill.

Errores: `400 invalid_fixed`, `400 invalid_filter`, `400 invalid_date`/`invalid_date_range`/`invalid_limit`, `404 currency_not_found`, `503 no_data`.

### `GET /v2/platforms`

Lista las plataformas habilitadas, su disponibilidad, la última recolección y los códigos de moneda disponibles:

```bash
curl -H "X-API-Key: $KEY" -H "X-API-Secret: $SECRET" \
  'http://localhost:8080/v2/platforms'
```

```json
{
  "generated_at": "2026-12-12T00:20:00Z",
  "data": [
    {
      "platform": "eltoque",
      "enabled": true,
      "available": true,
      "last_collected_at": "2026-12-12T00:15:00Z",
      "currencies": ["USD", "ECU", "MLC", "USDT_TRC20"]
    },
    {
      "platform": "qvapay",
      "enabled": true,
      "available": true,
      "last_collected_at": "2026-12-12T00:15:31Z",
      "currencies": ["BANDECPREPAGO", "BANK_CUP", "BANK_MLC", "ZELLE"]
    }
  ]
}
```

### QvaPay

El collector usa `GET https://api.qvapay.com/p2p/averages`, un endpoint público que devuelve los promedios P2P por moneda. QvaPay recalcula los datos cada ~5 minutos y los cachea.

- Si `QVAPAY_APP_ID` y `QVAPAY_APP_SECRET` están configurados, el collector envía los headers `app-id`/`app-secret`. El endpoint de promedios no los exige, pero las credenciales son necesarias para `/p2p` y `/v2/info`.
- Se ignoran monedas con `count=0` o tasa 0.
- Se guardan `average`, `median`, `count`, `window_hours` y el resto de campos en `metadata`.
- `window_hours` puede ser `24`, `72` o `168` según la liquidez de la moneda.
- `updated_at` es la hora de recálculo/caché del agregado, no la hora exacta de cada operación.
- Si QvaPay incluye monedas cripto con operaciones P2P, su tasa sigue el ratio `receive/amount` de QvaPay; no es directamente comparable con las tasas fiat.
- Otras fuentes evaluadas: `/p2p/completed_pairs_average` (detalle por moneda), `/p2p` (ofertas, requiere credenciales y permisos P2P), `/p2p/nostr` (ofertas/operaciones firmadas) y `/coins/price-history/:tick` (histórico USD de criptos). La v2 usa solo `/p2p/averages`.

### Rate limit

Cada key tiene su RPM. La respuesta incluye:

```http
X-RateLimit-Limit: 60
X-RateLimit-Remaining: 59
X-RateLimit-Reset: <unix>
Retry-After: 60   # solo en 429
```

### `GET /healthz`

Público. Devuelve estado de DB, cantidad de registros y última fecha recolectada.

## Panel de administración

1. Entra a `/admin` e inicia sesión con el superadmin de las variables de entorno.
2. Crea una key indicando nombre y RPM.
3. El **secret se muestra una sola vez**. Cópialo.
4. Desde el detalle puedes ajustar el RPM, revocar, reactivar o rotar el secret.
5. El dashboard muestra consumo agregado de las últimas 24 horas; el detalle muestra 24h/7d/30d.

### Diagnóstico

`/admin/diagnostics` muestra el estado de la base de datos para depurar la app y las consultas a ElToque y QvaPay:

- Tasas más recientes por moneda (v1) y últimas tasas por plataforma (v2), filtrable por moneda y plataforma.
- Estado de las plataformas habilitadas, endpoint e intervalo de QvaPay.
- Errores de sincronización (`sync_errors`) con plataforma y detalle.
- Peticiones API (`api_requests`) y fallos de autenticación (`auth_failures`), filtrables por key.
- Botón **Recolectar ahora** para ejecutar todos los collectors al instante.
- La página se refresca automáticamente cada 30 segundos; también hay botón **Actualizar**.

## Trazabilidad

Cada llamada autenticada a `/v1/*` y `/v2/*` se registra en `api_requests`:

- `api_key_id`, método, path, query, status.
- `request_bytes`, `response_bytes`, `duration_ms`.
- `remote_ip`, `user_agent`, `created_at`.

Los intentos con key/secret inválidos o keys revocadas se registran en `auth_failures` (sin guardar el secret).

## Docker

```bash
docker compose up --build
```

La base de datos se persiste en el volumen `toque-data` (`/data/toque.db`). El servicio escucha en el puerto definido por `PORT` (por defecto `8080`); el puerto publicado en el host se puede ajustar con `TOQUE_API_PORT`.

> En producción termina TLS en un reverse proxy y deja `COOKIE_SECURE=true`.

## CI/CD (GitHub Actions → VPS)

El workflow `.github/workflows/deploy.yml` se dispara con cada push a `main` (y manualmente):

1. Ejecuta `go vet` y `go test`.
2. Construye y publica la imagen en GHCR (`toque-api-latest` y `toque-api-<sha>`).
3. Copia `docker-compose.yml` a la VPS y despliega con `docker compose` en `/docker/toque-api`.
4. Espera a que el healthcheck del contenedor esté `healthy`.

### Secrets del repositorio

| Secret | Descripción |
|---|---|
| `VPS_HOST` | IP o host de la VPS |
| `VPS_USER` | Usuario SSH |
| `VPS_SSH_KEY` | Clave privada SSH |
| `VPS_SSH_KEY_PASSPHRASE` | Passphrase de la clave (si tiene) |
| `GHCR_PULL_TOKEN` | PAT con `read:packages` para que la VPS descargue la imagen |
| `ELTOQUE_API_KEY` | Bearer token de ElToque |
| `QVAPAY_APP_ID` | App ID de QvaPay (opcional) |
| `QVAPAY_APP_SECRET` | App Secret de QvaPay (opcional) |
| `SUPERADMIN_USERNAME` | Usuario del panel |
| `SUPERADMIN_PASSWORD_HASH` | SHA-256 hex de la contraseña del panel |
| `SESSION_SECRET` | Secreto para firmar la cookie de sesión |
| `API_SECRET_PEPPER` | Pepper para hashear los api secrets |

### Variables del repositorio (opcionales)

| Variable | Default |
|---|---|
| `PORT` | `8080` |
| `TOQUE_API_PORT` | igual a `PORT` |
| `ELTOQUE_BASE_URL` | `https://tasas.eltoque.com/v1/trmi` |
| `QVAPAY_ENABLED` | vacío (se habilita si hay `QVAPAY_APP_ID` + `QVAPAY_APP_SECRET`) |
| `QVAPAY_BASE_URL` | `https://api.qvapay.com` |
| `QVAPAY_FETCH_INTERVAL` | `5m` |
| `COOKIE_SECURE` | `false` (usa `true` detrás de HTTPS) |
| `TRUST_PROXY_HEADERS` | `false` |
| `LOG_LEVEL` | `info` |
| `FETCH_INTERVAL` | `5m` |
| `SAMPLE_SIZE` | `25` |
| `RETENTION` | `720h` |
| `REQUEST_LOG_RETENTION` | `2160h` |
| `AUTH_FAILURE_RETENTION` | `720h` |
| `RATE_LIMIT_PER_MINUTE` | `60` |
| `RATE_LIMIT_BURST` | `60` |
| `LOGIN_RATE_LIMIT_PER_MINUTE` | `5` |
| `ADMIN_SESSION_TTL` | `12h` |

Notas:

- Si el paquete de GHCR es público, puedes dejar `GHCR_PULL_TOKEN` vacío; el workflow omite el login.
- El workflow usa `COOKIE_SECURE=false` por defecto para que el login funcione por HTTP directo. Si publicas el panel detrás de HTTPS, define la variable `COOKIE_SECURE=true`.
- El volumen de SQLite se deriva del nombre del directorio de despliegue. Mantén `DEPLOY_DIR` estable (`/docker/toque-api`) para conservar la base de datos.
- El `docker-compose.yml` sirve para local (`docker compose up --build`) y para producción (imagen de GHCR + `--no-build`).
- Si defines `QVAPAY_APP_ID`/`QVAPAY_APP_SECRET`, la v2 recolecta QvaPay. Sin ellos, el servicio sigue arrancando y `/v2/rates` solo devuelve `eltoque`. Tras probar credenciales temporales, rota el secret en QvaPay y actualiza el secreto de GitHub.

## Pruebas

```bash
go test ./...
go vet ./...
gofmt -l .
```

## Notas

- No cambies `API_SECRET_PEPPER` después de crear keys: invalida todos los secrets existentes.
- Si `SESSION_SECRET` se deja vacío, el proceso genera uno efímero y las sesiones admin se pierden al reiniciar.
- ElToque devuelve la hora local de Cuba (`America/Havana`); el collector usa esa zona con `time/tzdata` embebido.
- Se almacenan todas las claves de `tasas`, incluyendo `BTC` si viene en la respuesta.
- La v2 usa la tabla `platform_rates` y conserva la tabla `rates` de la v1. Al migrar, el histórico de ElToque se copia a `platform_rates`; el collector de ElToque escribe en ambas tablas.
- El histórico de QvaPay empieza en la primera recolección. `/p2p/averages` devuelve el agregado actual, no una serie histórica.
- El rate limit y las sesiones viven en memoria: se reinician al reiniciar el proceso. Para múltiples réplicas haría falta un almacén compartido.
- La API no debe exponerse sin TLS si se usa `COOKIE_SECURE=true`.
