import random
import string
from datetime import datetime, timezone

from runtime import run

ORDER_STATUS_INITIAL = "received"
ESTIMATED_DELIVERY_MINUTES = {"delivery": (40, 60), "pickup": (25, 35)}


def generate_order_id():
    timestamp = datetime.now(timezone.utc).strftime("%Y%m%d%H%M")
    suffix = "".join(random.choices(string.ascii_uppercase + string.digits, k=4))
    return f"BN-{timestamp}-{suffix}"


def calculate_items_subtotal(items):
    subtotal = 0.0
    for item in items:
        unit_price = float(item.get("unit_price", 0))
        quantity = int(item.get("quantity", 1))
        crust = item.get("crust", "none")
        crust_extra = 8.0 if crust and crust != "none" else 0.0
        subtotal += (unit_price + crust_extra) * quantity
    return round(subtotal, 2)


def validate_payload(payload):
    errors = []

    if not str(payload.get("customer_name", "")).strip():
        errors.append("customer_name é obrigatório")

    if not str(payload.get("customer_phone", "")).strip():
        errors.append("customer_phone é obrigatório")

    order_type = payload.get("order_type")
    if order_type not in ("delivery", "pickup"):
        errors.append("order_type deve ser 'delivery' ou 'pickup'")

    if order_type == "delivery" and not str(payload.get("delivery_address", "")).strip():
        errors.append("delivery_address é obrigatório para pedidos de entrega")

    items = payload.get("items")
    if not isinstance(items, list) or len(items) == 0:
        errors.append("items deve conter ao menos um item")

    payment_method = payload.get("payment_method")
    valid_methods = ("pix", "credit_card", "debit_card", "cash")
    if payment_method not in valid_methods:
        errors.append(f"payment_method deve ser um de: {', '.join(valid_methods)}")

    return errors


def handler(payload):
    errors = validate_payload(payload)
    if errors:
        return {
            "type": "function_call_output",
            "name": "create_order",
            "output": {"success": False, "errors": errors},
        }

    order_id = generate_order_id()
    order_type = payload["order_type"]
    items = payload["items"]
    delivery_fee = float(payload.get("delivery_fee", 0))
    items_subtotal = calculate_items_subtotal(items)
    total_declared = float(payload.get("total", 0))

    est_min, est_max = ESTIMATED_DELIVERY_MINUTES[order_type]
    created_at = datetime.now(timezone.utc).isoformat()

    order = {
        "order_id": order_id,
        "status": ORDER_STATUS_INITIAL,
        "created_at": created_at,
        "customer_name": str(payload["customer_name"]).strip(),
        "customer_phone": str(payload["customer_phone"]).strip(),
        "order_type": order_type,
        "delivery_address": str(payload.get("delivery_address", "")).strip() or None,
        "items": items,
        "items_subtotal": items_subtotal,
        "delivery_fee": delivery_fee,
        "total": total_declared if total_declared > 0 else round(items_subtotal + delivery_fee, 2),
        "payment_method": payload["payment_method"],
        "change_for": payload.get("change_for"),
        "promotion_applied": payload.get("promotion_applied"),
        "estimated_time": f"{est_min} a {est_max} minutos",
    }

    return {
        "type": "function_call_output",
        "name": "create_order",
        "output": {
            "success": True,
            "order": order,
            "message": (
                f"Pedido #{order_id} registrado com sucesso! "
                f"Tempo estimado: {est_min} a {est_max} minutos."
            ),
        },
    }


if __name__ == "__main__":
    raise SystemExit(run(handler))
