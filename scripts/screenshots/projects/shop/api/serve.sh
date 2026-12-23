#!/bin/sh
# Stands in for the shop's API: writes the log of one that is in use.
log() { echo "$(date -u +%FT%TZ) $*"; }

log INFO "connected to db:5432"
log INFO "listening on :3000"
n=0
while true; do
	n=$((n + 1))
	id=$((RANDOM % 900 + 100))
	ms=$((RANDOM % 40 + 3))
	case $((n % 15)) in
	1 | 6 | 11) log INFO "GET /api/products?page=$((RANDOM % 8 + 1)) 200 ${ms}ms" ;;
	3 | 9) log INFO "GET /api/cart 200 ${ms}ms" ;;
	4) log INFO "POST /api/cart/items 201 ${ms}ms" ;;
	7) log WARN "slow query: SELECT * FROM orders WHERE customer_id = $id (1$id ms)" ;;
	10) log INFO "POST /api/orders 201 ${ms}ms" ;;
	12) log INFO "order $id confirmed" ;;
	13) log ERROR "payment for order $id declined: card expired" ;;
	*) log INFO "GET /api/products/$id 200 ${ms}ms" ;;
	esac
	sleep 1
done
