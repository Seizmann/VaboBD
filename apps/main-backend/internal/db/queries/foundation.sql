-- name: ListCategories :many
SELECT id, name, slug, description, display_order, is_active
FROM public.categories
WHERE is_active = true
ORDER BY display_order, name;

-- name: GetSettingByKey :one
SELECT key, value, description
FROM public.settings
WHERE key = $1;
