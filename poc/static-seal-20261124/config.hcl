ui = false
disable_mlock = true
api_addr = "http://127.0.0.1:8200"
cluster_addr = "http://127.0.0.1:8201"

# Single-node integrated storage (matches the platform chart; OpenBao 2.x
# ships raft as the built-in storage backend).
storage "raft" {
  path = "/openbao/data"
}

listener "tcp" {
  address         = "0.0.0.0:8200"
  cluster_address = "0.0.0.0:8201"
  tls_disable     = 1
}

# OpenBao 2.7 built-in static key auto-unseal.
# 32-byte key loaded read-only from the mounted secrets directory.
# current_key_id must permanently identify exactly this key content.
seal "static" {
  current_key_id = "proto-20261124-1"
  current_key    = "file:///openbao/secrets/unseal-proto-1.key"
}
