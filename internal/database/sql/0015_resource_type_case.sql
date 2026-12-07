-- Unit type name and code are unique per department ignoring letter case.
-- Fire Truck and fire truck are the same name. ENG-6157 and Eng-6157 are the same code.
-- A blank code stays optional, so more than one unit type may have no code.
-- An older row keeps its name or code. A later case-variant gets a short id suffix
-- so this migration can finish where those duplicates already exist.

UPDATE resource_type r
SET name = left(r.name, 220) || ' [' || substr(r.id::text, 1, 8) || ']'
WHERE r.id IN (
    SELECT id FROM (
        SELECT id, row_number() OVER (
            PARTITION BY department_id, lower(name)
            ORDER BY created_at, id
        ) AS rn
        FROM resource_type
    ) d
    WHERE rn > 1
);

UPDATE resource_type r
SET code = left(r.code, 50) || '-' || substr(r.id::text, 1, 8)
WHERE r.id IN (
    SELECT id FROM (
        SELECT id, row_number() OVER (
            PARTITION BY department_id, lower(code)
            ORDER BY created_at, id
        ) AS rn
        FROM resource_type
        WHERE code <> ''
    ) d
    WHERE rn > 1
);

ALTER TABLE resource_type
    DROP CONSTRAINT IF EXISTS uq_resource_type_department_name;

DROP INDEX IF EXISTS uq_resource_type_department_code;

CREATE UNIQUE INDEX uq_resource_type_department_name
    ON resource_type (department_id, lower(name));

CREATE UNIQUE INDEX uq_resource_type_department_code
    ON resource_type (department_id, lower(code))
    WHERE code <> '';
