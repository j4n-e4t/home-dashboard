-- name: CountLinks :one
SELECT COUNT(*)
FROM links;

-- name: ListLinks :many
SELECT id, name, url, icon_url, sort_order, page_id, created_at, updated_at
FROM links
ORDER BY sort_order ASC, name ASC;

-- name: ListLinksByPage :many
SELECT id, name, url, icon_url, sort_order, page_id, created_at, updated_at
FROM links
WHERE page_id = ?
ORDER BY sort_order ASC, name ASC;

-- name: SearchLinks :many
SELECT id, name, url, icon_url, sort_order, page_id, created_at, updated_at
FROM links
WHERE page_id = ?
  AND (name LIKE ? OR url LIKE ?)
ORDER BY sort_order ASC, name ASC;

-- name: GetLink :one
SELECT id, name, url, icon_url, sort_order, page_id, created_at, updated_at
FROM links
WHERE id = ?;

-- name: CreateLink :one
INSERT INTO links (name, url, icon_url, sort_order, page_id)
VALUES (?, ?, ?, ?, ?)
RETURNING id, name, url, icon_url, sort_order, page_id, created_at, updated_at;

-- name: UpdateLink :exec
UPDATE links
SET
    name = ?,
    url = ?,
    icon_url = ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: DeleteLink :exec
DELETE FROM links WHERE id = ?;

-- name: CreatePage :one
INSERT INTO pages (name, sort_order)
VALUES (?, ?)
RETURNING id, name, sort_order, created_at, updated_at;

-- name: ListPages :many
SELECT id, name, sort_order, created_at, updated_at
FROM pages
ORDER BY sort_order ASC, name ASC;

-- name: GetPage :one
SELECT id, name, sort_order, created_at, updated_at
FROM pages
WHERE id = ?;

-- name: UpdatePage :exec
UPDATE pages
SET name = ?, updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: DeletePage :exec
DELETE FROM pages WHERE id = ?;

-- name: CountPages :one
SELECT COUNT(*) FROM pages;
