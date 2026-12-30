# Laboratorio Docker Multi-Stage y Compose (`tareas-api`)

Práctica de laboratorio universitaria sobre **10 puntos** enfocada en empaquetar una aplicación multicapa en contenedores mediante un `Dockerfile` multi-stage, diferenciar variables de entorno (`ARG`/`ENV`) y `CMD` vs. `ENTRYPOINT`, y orquestar servicios con **Docker Compose v2** y **PostgreSQL 16-alpine**, contrastando técnicamente contenedores frente a máquinas virtuales (VM).

- **Universidad:** Universidad Nacional de Loja
- **Asignatura:** Computación en la nube - 6 ciclo
- **Estudiante:** Kevin Joel Nole Cabrera
- **Docente:** Ing. Cristian Narváez G. Mg.Sc

---

## Arquitectura

```text
Cliente HTTP (curl / Postman / navegador)
        │
        ▼  localhost:8080 (TCP)
┌──────────────────────────────────────────────────────────┐
│ Red bridge dedicada: lab-docker-multistage_backend_net   │
│                                                          │
│  [app: lab_tareas_app]                                   │
│   ├─ Imagen: tareas-api:multistage (alpine:3.21)         │
│   ├─ Usuario: appuser (UID/GID 10001)                    │
│   ├─ Healthcheck: /app/server -healthcheck               │
│   └─ Conexión DNS interna: db:5432                       │
│                   │                                      │
│                   ▼                                      │
│  [db: lab_tareas_db]                                     │
│   ├─ Imagen: postgres:16-alpine                          │
│   ├─ Puerto host (solo loopback): 127.0.0.1:5432         │
│   ├─ Healthcheck: pg_isready                             │
│   ├─ Bind mount inicial: ./db/init.sql (:ro)             │
│   └─ Volumen nombrado: lab-docker-multistage_pgdata      │
└──────────────────────────────────────────────────────────┘
```

El servicio `app` depende de `db` con `condition: service_healthy` para evitar condiciones de carrera durante el arranque.

---

## Estructura del repositorio

```text
lab-docker-multistage/
├── .dockerignore              # Excluye .git, .env, docs/ y db/ del contexto de build
├── .env.example               # Plantilla de variables sin secretos reales
├── .gitignore                 # Excluye .env, binarios locales y auxiliares de LaTeX
├── Dockerfile                 # Build multi-stage optimizado (builder -> runtime)
├── Dockerfile.baseline        # Imagen de referencia sin optimizar (etapa única)
├── README.md                  # Guía reproducible del laboratorio
├── docker-compose.yml         # Orquestación Compose v2 (sin atributo obsoleto 'version:')
├── go.mod                     # Módulo Go 1.23 ([github.com/lib/pq](https://github.com/lib/pq) v1.10.9)
├── cmd/
│   └── server/
│       └── main.go            # API REST (/health, /ready, CRUD /tasks)
├── db/
│   └── init.sql               # Esquema inicial e inserción semilla idempotente
└── docs/
    ├── informe_laboratorio.tex
    └── evidencias/            # Capturas de ejecución del laboratorio
```

---

## Requisitos previos

- **Docker Engine / Docker Desktop** con **Docker Compose v2** (`docker --version` y `docker compose version`).
- **Git** y un cliente HTTP: `curl` (`curl.exe` en Windows PowerShell) o **Postman**.
- *(Opcional)* **TeX Live / MiKTeX** (`pdflatex`) u **Overleaf** para compilar el informe PDF en `docs/informe_laboratorio.tex`.

---

## Configuración e inicio rápido

1. **Clonar el repositorio:**
   ```bash
   git clone [COMPLETAR: [https://github.com/usuario/lab-docker-multistage.git](https://github.com/usuario/lab-docker-multistage.git)]
   cd lab-docker-multistage
   ```

2. **Crear el archivo local `.env` desde la plantilla** *(nunca subir `.env` a Git)*:
   - **Linux / macOS / Git Bash:**
     ```bash
     cp .env.example .env
     ```
   - **Windows PowerShell:**
     ```powershell
     Copy-Item .env.example .env
     ```
   Edita `.env` y asigna una contraseña local en `POSTGRES_PASSWORD`.

3. **Validar la configuración de Compose y levantar los servicios:**
   ```bash
   docker compose config
   docker compose up -d --build
   docker compose ps
   ```
   Ambos contenedores (`lab_tareas_db` y `lab_tareas_app`) deben aparecer con estado `Up ... (healthy)`.

---

## Endpoints de la API

| Método | Ruta | Descripción |
|---|---|---|
| `GET` | `/health` | Estado del servicio (*liveness*), versión, `build_date`, saludo y estado de BD |
| `GET` | `/ready` | Disponibilidad real (*readiness*) con `ping` a PostgreSQL |
| `GET` | `/tasks` | Lista todas las tareas ordenadas por `id` |
| `GET` | `/tasks/{id}` | Obtiene una tarea por `id` |
| `POST` | `/tasks` | Crea una tarea (`{"title": "..."}`) |
| `PATCH` | `/tasks/{id}` | Actualiza `title` y/o `done` |
| `DELETE` | `/tasks/{id}` | Elimina una tarea |

---

## Verificación operativa (Actividad 4)

### Puertos y endpoints

**Linux / macOS / Git Bash:**
```bash
docker compose port app 8080
docker compose port db 5432
curl -i http://localhost:8080/health
curl -i http://localhost:8080/ready
curl -s http://localhost:8080/tasks
```

**Windows PowerShell:**
```powershell
docker compose port app 8080
docker compose port db 5432
curl.exe -i http://localhost:8080/health
curl.exe -i http://localhost:8080/ready
curl.exe -s http://localhost:8080/tasks
```

### Logs y ejecución de comandos (`exec`)

```bash
# Logs en vivo, con cola y filtro temporal
docker compose logs -f --tail=50 app
docker compose logs --since=10m db

# Verificar usuario no-root y variables de entorno en app
docker compose exec app sh -c "whoami && id && env | grep -E '^(APP_|DB_|LOG_)' | sort"

# Consultar registros en PostgreSQL (reemplazar credenciales si difieren de .env)
docker compose exec db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT * FROM tasks ORDER BY id;"'
```

### Prueba de persistencia de datos

1. Insertar una tarea de control:
   - **Bash:**
     ```bash
     curl -s -X POST http://localhost:8080/tasks \
       -H "Content-Type: application/json" \
       -d '{"title":"Persistir tras down"}'
     ```
   - **PowerShell:**
     ```powershell
     Invoke-RestMethod -Uri "http://localhost:8080/tasks" -Method Post \
       -ContentType "application/json" -Body '{"title":"Persistir tras down"}'
     ```
2. Bajar y volver a levantar **sin** `-v`:
   ```bash
   docker compose down
   docker compose up -d
   docker compose ps
   ```
3. Volver a consultar `http://localhost:8080/tasks`: el registro debe seguir almacenado en `lab-docker-multistage_pgdata`.

> **Nota:** `docker compose down -v` **elimina** el volumen nombrado `pgdata` y todos los datos de PostgreSQL. Úsalo solo si deseas reiniciar la base de datos desde cero.

---

## Experimentos `CMD` vs. `ENTRYPOINT` (Actividad 2)

Se usa el puerto `18080` para no interferir con `lab_tareas_app` en el puerto `8080`:

```bash
# Experimento 1: ENTRYPOINT + CMD por defecto (y cierre limpio con SIGTERM)
docker run -d --name exp1 -p 18080:8080 tareas-api:multistage
curl -s http://localhost:18080/health
docker exec exp1 ps -o pid,user,args
docker stop exp1 && docker logs exp1 && docker rm exp1

# Experimento 2: sobrescribir CMD manteniendo ENTRYPOINT
docker run --rm tareas-api:multistage -version
docker run -d --rm --name exp2 -p 18080:8080 tareas-api:multistage \
  -greeting "Saludo sobreescrito via CMD"
curl -s http://localhost:18080/health
docker stop exp2

# Experimento 3: reemplazar ENTRYPOINT con --entrypoint para auditar la imagen
docker run --rm --entrypoint /bin/sh tareas-api:multistage \
  -c "whoami && id && ls -lh /app && (which go || echo 'go no presente (correcto)')"
```

*(En PowerShell, usa `curl.exe` en lugar de `curl` y `Start-Sleep -Seconds 2` antes de consultar `/health`.)*

---

## Medición y resultados multi-stage (Actividad 5)

Comandos utilizados para construir y comparar ambas imágenes sin caché:

```bash
docker build --no-cache -f Dockerfile.baseline -t tareas-api:baseline .
docker build --no-cache -f Dockerfile -t tareas-api:multistage \
  --build-arg APP_VERSION=1.0.0 \
  --build-arg BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)" .

docker image ls tareas-api
docker history --human tareas-api:baseline
docker history --human tareas-api:multistage
docker image inspect tareas-api:baseline \
  --format 'SizeBytes={{.Size}} Layers={{len .RootFS.Layers}} User={{.Config.User}}'
docker image inspect tareas-api:multistage \
  --format 'SizeBytes={{.Size}} Layers={{len .RootFS.Layers}} User={{.Config.User}}'
```

### Resultados obtenidos en el entorno de pruebas

$$\text{Reducción (\%)} = \frac{933\,122\,210 - 15\,446\,628}{933\,122\,210} \times 100 = 98.34\%$$

| Métrica | `tareas-api:baseline` | `tareas-api:multistage` | Mejora / Diferencia |
|---|---|---|---|
| Image ID | `5450e2b0ae3a` | `88bf1ddccafa` | Artefacto distinto |
| Imagen base | `golang:1.23-bookworm` | `alpine:3.21` | Debian + SDK → Alpine mínimo |
| Tamaño (`docker image ls`) | `933 MB` | `15.4 MB` | `-917.6 MB` (`-98.34%`) |
| Tamaño exacto (`inspect`) | `933,122,210 bytes` (`933.12 MB`) | `15,446,628 bytes` (`15.45 MB`) | `-917,675,582 bytes` (`~60.4×` menor) |
| Capas (`RootFS.Layers`) | `10` | `4` | `-6 capas` (`-60%`) |
| Usuario (`Config.User`) | `root` (vacío = UID `0`) | `10001:10001` (`appuser`) | Privilegio mínimo |
| Herramientas auditadas | `go`, `gcc`, `curl`, `wget` | Solo `wget` (BusyBox) | Sin compiladores ni `curl` |
| Código fuente en imagen | Presente (`COPY . .`) | Ausente | Solo binario estático (`6.74 MB` dec. / `6.4M` MiB) |
| Tiempo BuildKit (`--no-cache`) | `92.2 s` *(67.3 s pull + 19.9 s build)* | `22.5 s` *(bases cacheadas; 15.4 s build)* | Compilación Go más rápida |

> **Hallazgo de seguridad:** `wget` permanece en `tareas-api:multistage` porque forma parte de BusyBox en `alpine:3.21`. En entornos productivos de alta criticidad, migrar la etapa `runtime` a `scratch` o `gcr.io/distroless/static` eliminaría también `wget` y `/bin/sh`.

---

## Limpieza segura

```bash
# Detener y eliminar contenedores y red (conserva los datos en pgdata)
docker compose down

# Reinicio total (BORRA contenedores, red y el volumen pgdata)
docker compose down -v

# Eliminar imágenes creadas para la práctica
docker image rm tareas-api:baseline tareas-api:multistage
```

---

## Solución de problemas frecuentes

| Problema | Causa probable | Solución |
|---|---|---|
| `The "POSTGRES_*" variable is not set` | Falta el archivo `.env` o tiene otro nombre (ej. `.env.txt`) | Copiar `.env.example` a `.env` en la misma carpeta que `docker-compose.yml` y validar con `docker compose config`. |
| `Internal Server Error` en `//./pipe/docker_engine` (Windows) | Backend de Docker Desktop / WSL2 detenido o colgado | Reiniciar Docker Desktop (*Restart*) o ejecutar `wsl --shutdown` y reabrir Docker Desktop. |
| `port is already allocated` en `8080` o `5432` | Otro proceso local ocupa el puerto | Cambiar `HOST_PORT` o `DB_HOST_PORT` en `.env` y ejecutar `docker compose up -d`. |
| `db/init.sql` no se vuelve a ejecutar tras editarlo | PostgreSQL solo corre `initdb.d` con el volumen vacío | Ejecutar `docker compose down -v && docker compose up -d` *(borra datos previos)*. |
| En PowerShell fallan `-X`, `-H`, `-d` con `curl` | `curl` es alias de `Invoke-WebRequest` | Usar `curl.exe`, `Invoke-RestMethod` o Git Bash. |

---

## Compilación del informe PDF

El informe completo en LaTeX está en `docs/informe_laboratorio.tex` (no requiere `--shell-escape`):

```bash
cd docs
pdflatex -interaction=nonstopmode informe_laboratorio.tex
pdflatex -interaction=nonstopmode informe_laboratorio.tex
```

También puede subirse a **Overleaf** junto con la carpeta `docs/evidencias/` usando el compilador `pdfLaTeX`.