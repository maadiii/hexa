-- name: ClaimKey :execrows
INSERT INTO idempotency_keys (scope, owner_id, key, request_hash)
VALUES (@scope, @owner_id, @key, @request_hash)
ON CONFLICT (scope, owner_id, key) DO NOTHING;

-- name: GetKey :one
SELECT request_hash, response FROM idempotency_keys
WHERE scope = @scope AND owner_id = @owner_id AND key = @key;

-- name: CompleteKey :exec
UPDATE idempotency_keys SET response = @response
WHERE scope = @scope AND owner_id = @owner_id AND key = @key;
