-- name: ClaimKey :execrows
INSERT INTO idempotency_keys (scope, key, request_hash)
VALUES (@scope, @key, @request_hash)
ON CONFLICT (scope, key) DO NOTHING;

-- name: GetKey :one
SELECT request_hash, response FROM idempotency_keys
WHERE scope = @scope AND key = @key;

-- name: CompleteKey :exec
UPDATE idempotency_keys SET response = @response
WHERE scope = @scope AND key = @key;
