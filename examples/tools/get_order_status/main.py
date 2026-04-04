from runtime import run

STATUS_LABELS = {
    "received":    "Pedido recebido — aguardando início do preparo",
    "preparing":   "Em preparo — nossa equipe está montando sua pizza",
    "in_oven":     "No forno — pizza assando no forno a lenha",
    "ready":       "Pronto — embalado e aguardando entregador / retirada",
    "on_the_way":  "Saiu para entrega — entregador a caminho",
    "delivered":   "Entregue — bom apetite!",
    "cancelled":   "Pedido cancelado",
}

MOCK_ORDERS = {
    "BN-202505251830-XK7Q": {
        "order_id": "BN-202505251830-XK7Q",
        "customer_name": "Ana Paula",
        "order_type": "delivery",
        "status": "on_the_way",
        "items_summary": "1x Quatro Queijos Grande + 1x Coca-Cola 2L",
        "total": 76.80,
        "estimated_remaining": "10 a 15 minutos",
    },
    "BN-202505251900-AB3F": {
        "order_id": "BN-202505251900-AB3F",
        "customer_name": "Carlos Eduardo",
        "order_type": "pickup",
        "status": "ready",
        "items_summary": "1x Bella Napoli Grande + 1x Pepperoni Média",
        "total": 114.80,
        "estimated_remaining": "Pronto para retirada",
    },
}


def handler(payload):
    order_id = str(payload.get("order_id", "")).strip()
    customer_phone = str(payload.get("customer_phone", "")).strip()

    if not order_id and not customer_phone:
        return {
            "type": "function_call_output",
            "name": "get_order_status",
            "output": {
                "success": False,
                "error": "Informe o número do pedido ou o telefone do cliente para consultar o status.",
            },
        }

    order = None
    if order_id and order_id in MOCK_ORDERS:
        order = MOCK_ORDERS[order_id]

    if order is None:
        return {
            "type": "function_call_output",
            "name": "get_order_status",
            "output": {
                "success": False,
                "error": (
                    f"Pedido não encontrado para os dados informados. "
                    "Verifique o número do pedido ou entre em contato pelo WhatsApp (16) 98847-3291."
                ),
            },
        }

    status_code = order.get("status", "received")
    status_label = STATUS_LABELS.get(status_code, status_code)

    return {
        "type": "function_call_output",
        "name": "get_order_status",
        "output": {
            "success": True,
            "order_id": order["order_id"],
            "customer_name": order["customer_name"],
            "order_type": order["order_type"],
            "status": status_code,
            "status_label": status_label,
            "items_summary": order.get("items_summary"),
            "total": order.get("total"),
            "estimated_remaining": order.get("estimated_remaining"),
        },
    }


if __name__ == "__main__":
    raise SystemExit(run(handler))
