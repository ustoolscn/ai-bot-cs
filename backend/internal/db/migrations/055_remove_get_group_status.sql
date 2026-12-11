-- Remove deprecated get_group_status built-in tool from skills and service settings.

UPDATE skills
SET
  tools = COALESCE(
    (
      SELECT jsonb_agg(DISTINCT CASE WHEN elem = 'get_group_status' THEN 'get_service_status' ELSE elem END)
      FROM jsonb_array_elements_text(tools) AS elem
    ),
    '[]'::jsonb
  ),
  instructions = replace(instructions, 'get_group_status', 'get_service_status'),
  updated_at = now()
WHERE (jsonb_typeof(tools) = 'array' AND tools ? 'get_group_status')
   OR instructions LIKE '%get_group_status%';

UPDATE bot_services
SET settings = jsonb_set(
  settings,
  '{toolNames}',
  COALESCE(
    (
      SELECT jsonb_agg(elem)
      FROM jsonb_array_elements_text(settings->'toolNames') AS elem
      WHERE elem <> 'get_group_status'
    ),
    '[]'::jsonb
  )
)
WHERE jsonb_typeof(settings->'toolNames') = 'array'
  AND (settings->'toolNames') ? 'get_group_status';
