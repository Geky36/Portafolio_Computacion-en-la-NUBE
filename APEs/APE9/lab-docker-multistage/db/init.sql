-- Esquema inicial ejecutado únicamente cuando el volumen pgdata está vacío.
CREATE TABLE IF NOT EXISTS tasks (
    id         SERIAL PRIMARY KEY,
    title      VARCHAR(200) NOT NULL,
    done       BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- Semilla idempotente de verificación
INSERT INTO tasks (title, done)
SELECT v.title, v.done
FROM (VALUES
    ('Verificar Dockerfile multi-stage', FALSE),
    ('Probar persistencia con volumen nombrado', FALSE)
) AS v(title, done)
WHERE NOT EXISTS (SELECT 1 FROM tasks);