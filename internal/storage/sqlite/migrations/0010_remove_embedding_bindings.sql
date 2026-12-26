DELETE FROM model_slot_assignments
WHERE model_binding_id IN (
  SELECT id
  FROM model_bindings
  WHERE deleted_at_ms IS NULL
    AND (
      recommended_format = 'embedding'
      OR native_formats_json LIKE '%"embedding"%'
      OR capabilities_json LIKE '%"embedding"%'
    )
);

UPDATE model_bindings
SET deleted_at_ms = updated_at_ms,
    revision = revision + 1
WHERE deleted_at_ms IS NULL
  AND (
    recommended_format = 'embedding'
    OR native_formats_json LIKE '%"embedding"%'
    OR capabilities_json LIKE '%"embedding"%'
  );
