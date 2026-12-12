# AGENTS.md

Convenciones de este repositorio. Aplican igual a personas y a agentes.

Para qué es el servicio y cómo levantarlo, ver [README.md](README.md). Las
decisiones de diseño están en [docs/adr/](docs/adr/).

## Qué es esto

Exportador multi-tenant que lee una API paginada y escribe CSV gzip
particionado en S3 (o en disco local) para un datalake. Tiene una API Echo y un
CLI. Los datos son sintéticos.

De ahí salen las reglas que más cuestan caro cuando se olvidan:

- **`EXPORT_<DOMAIN>_ENABLED` tiene default `true`.** Un valor que no es
  booleano hace fallar el arranque.
- **Los tenants van en paralelo hasta `EXPORT_WORKERS`; los dominios de un
  tenant van en secuencia.** Paralelizar dominios rompe el tope de carga sobre
  la fuente ([ADR 0001](docs/adr/0001-worker-pool-per-tenant.md)).
- **El manifest se escribe al final.** Si falla, el job falla aunque los
  archivos ya estén subidos
  ([ADR 0002](docs/adr/0002-manifest-last.md)).
- **Un tenant o dominio que falla no aborta el job.** El job termina `partial`
  y el manifest lista los errores.
- **El tenant ID se valida antes de entrar a una key S3 o a un path.**
- **Los 4xx no se reintentan.** Se reintentan 429, 5xx y errores de red.
- **La paginación corta si la fuente repite el cursor.** Sin esa guarda, un
  cursor repetido es un loop infinito.
- **Columnas en orden fijo por dominio y header siempre**, aunque no haya
  filas.

## Antes de pushear

```bash
make test
make lint
```

El CI corre `go vet`, `go test -race` y `golangci-lint` (v2.11). Con eso tiene
que pasar localmente.

- La cobertura que importa es la del código nuevo del pull request. Un total
  alto esconde una función nueva sin cubrir.
- Table-driven cuando hay varios casos del mismo comportamiento.
- El nombre del test dice el comportamiento esperado, no el nombre de la
  función.
- Nada de `time.Sleep` para esperar goroutines: usar canales o
  `require.Eventually`.
- Los tests de concurrencia corren con `-race`. Un cambio que los rompe no se
  arregla bajando las goroutines.
- `make e2e` necesita `make docker-up` (LocalStack). El CI lo corre.

## Código

- Comentarios mínimos o ninguno. El porqué va en el ADR o en el PR. Un
  comentario se justifica cuando el código parece un error y no lo es.
- Escribir en el estilo del código que rodea al cambio.
- Nada de relleno. Si una línea no aporta algo que el lector no saca del código,
  sobra. Vale para comentarios, README, descripciones de PR y commits.
- Errores envueltos con `%w` y contexto de qué se estaba haciendo.
- Los datos son sintéticos. Nunca commitear secretos ni datos reales. La
  configuración se lee del entorno y se documenta en `.env.example`.
- Sin emojis en el código ni en la documentación.

## Commits

- En inglés, nivel B1, simple y directo.
- La primera palabra es un verbo en imperativo.
- Máximo 15 palabras.
- Sin prefijo de ticket.

Ejemplo: `Add retry limit for permanent source errors`

## Ramas

`feature/descripcion-corta` o `bugfix/descripcion-corta`, hasta cuatro palabras.

## Pull requests

- Descripción en inglés, lenguaje simple, sin relleno.
- Explicar el porqué, no solo el qué.
- Si el cambio toca comportamiento, flags o contrato, actualizar README, ADR
  y `.env.example` en el mismo PR.

Las correcciones sobre un PR abierto se hacen reescribiendo el commit, no
sumando commits de arreglo:

```bash
git commit --amend --no-edit
git push --force-with-lease
```
