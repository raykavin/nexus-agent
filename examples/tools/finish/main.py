from datetime import datetime, timezone

from runtime import run

REASON_LABELS = {
    "order_confirmed": "Pedido confirmado e pago",
    "no_order":        "Atendimento encerrado sem pedido",
    "outside_hours":   "Fora do horário de funcionamento",
    "client_request":  "Encerrado a pedido do cliente",
    "other":           "Encerrado",
}


def handler(payload):
    reason = str(payload.get("reason", "other")).strip()
    message = str(payload.get("message", "")).strip()
    order_id = str(payload.get("order_id", "")).strip() or None
    customer_name = str(payload.get("customer_name", "")).strip() or None

    reason_label = REASON_LABELS.get(reason, "Encerrado")
    finished_at = datetime.now(timezone.utc).isoformat()

    return {
        "type": "function_call_output",
        "name": "finish",
        "output": {
            "finished": True,
            "reason": reason,
            "reason_label": reason_label,
            "order_id": order_id,
            "customer_name": customer_name,
            "message": message,
            "finished_at": finished_at,
        },
    }


if __name__ == "__main__":
    raise SystemExit(run(handler))
