-- name: CreateProductFeedback :one
INSERT INTO product_feedback (user_id, category, message, route, language, source)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;
