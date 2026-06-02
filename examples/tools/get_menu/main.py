from runtime import run

MENU = {
    "tradicionais": [
        {"flavor": "Margherita",        "ingredients": "Molho de tomate, mussarela, tomate fatiado, manjericão fresco",                                        "price_media": 38.90, "price_grande": 49.90},
        {"flavor": "Calabresa",         "ingredients": "Molho de tomate, mussarela, calabresa fatiada, cebola roxa, azeitonas",                                "price_media": 41.90, "price_grande": 52.90},
        {"flavor": "Frango com Catupiry","ingredients": "Molho de tomate, mussarela, frango desfiado temperado, catupiry cremoso",                              "price_media": 43.90, "price_grande": 55.90},
        {"flavor": "Portuguesa",        "ingredients": "Molho de tomate, mussarela, presunto, ovo, cebola, pimentão, azeitonas",                               "price_media": 42.90, "price_grande": 54.90},
        {"flavor": "Quatro Queijos",    "ingredients": "Molho de tomate, mussarela, provolone, catupiry, parmesão",                                            "price_media": 45.90, "price_grande": 57.90},
        {"flavor": "Pepperoni",         "ingredients": "Molho de tomate, mussarela, pepperoni importado, orégano",                                             "price_media": 46.90, "price_grande": 59.90},
        {"flavor": "Napolitana",        "ingredients": "Molho de tomate, mussarela, tomate fatiado, alho, parmesão, manjericão",                               "price_media": 41.90, "price_grande": 53.90},
        {"flavor": "Vegetariana",       "ingredients": "Molho de tomate, mussarela, abobrinha, berinjela, pimentão, tomate cereja, rúcula",                    "price_media": 42.90, "price_grande": 54.90},
    ],
    "especiais": [
        {"flavor": "Bella Napoli",      "ingredients": "Molho de tomate, mussarela bufala, copa, rúcula, tomate cereja, parmesão lascado, azeite trufado",    "price_media": 53.90, "price_grande": 67.90},
        {"flavor": "Trufada",           "ingredients": "Molho de tomate, mussarela, cogumelos shiitake e shimeji, queijo brie, azeite trufado",               "price_media": 55.90, "price_grande": 69.90},
        {"flavor": "Camarão",           "ingredients": "Molho de tomate, mussarela, camarão ao alho e azeite, tomate fatiado, coentro",                       "price_media": 58.90, "price_grande": 72.90},
    ],
    "doces": [
        {"flavor": "Chocolate com Morango", "ingredients": "Creme de chocolate ao leite, morangos frescos, açúcar de confeiteiro",                            "price_media": 37.90, "price_grande": 48.90},
        {"flavor": "Prestígio",             "ingredients": "Creme de chocolate ao leite, coco ralado, leite condensado",                                      "price_media": 35.90, "price_grande": 46.90},
        {"flavor": "Banana com Canela",     "ingredients": "Banana caramelada, canela, leite condensado, creme de leite",                                     "price_media": 33.90, "price_grande": 44.90},
    ],
    "bebidas": [
        {"name": "Coca-Cola 2L",                  "price": 12.90},
        {"name": "Coca-Cola lata 350ml",           "price":  6.90},
        {"name": "Guaraná Antarctica 2L",          "price": 11.90},
        {"name": "Guaraná Antarctica lata 350ml",  "price":  6.90},
        {"name": "Suco de laranja natural 500ml",  "price":  9.90},
        {"name": "Água mineral 500ml",             "price":  4.50},
        {"name": "Cerveja Heineken long neck 330ml","price":  9.90},
    ],
    "bordas": [
        {"name": "Catupiry",   "extra_price": 8.00, "available_for": ["tradicionais", "especiais"]},
        {"name": "Cheddar",    "extra_price": 8.00, "available_for": ["tradicionais", "especiais"]},
        {"name": "Chocolate",  "extra_price": 8.00, "available_for": ["doces"]},
    ],
}

DELIVERY_FEES = [
    {"range": "Até 5 km",      "fee": 6.00},
    {"range": "5 km a 10 km",  "fee": 10.00},
    {"range": "Acima de 10 km","fee": None, "note": "Consultar disponibilidade pelo WhatsApp"},
]


def handler(payload):
    category = str(payload.get("category", "all")).strip().lower()
    flavor_filter = str(payload.get("flavor", "")).strip().lower()

    if flavor_filter:
        for cat_name, items in MENU.items():
            for item in items:
                item_name = item.get("flavor") or item.get("name", "")
                if flavor_filter in item_name.lower():
                    return {
                        "type": "function_call_output",
                        "name": "get_menu",
                        "output": {
                            "category": cat_name,
                            "item": item,
                        },
                    }
        return {
            "type": "function_call_output",
            "name": "get_menu",
            "output": {"error": f"Sabor '{payload.get('flavor')}' não encontrado no cardápio."},
        }

    if category == "all":
        result = {
            "menu": MENU,
            "delivery_fees": DELIVERY_FEES,
            "notes": [
                "Pizzas disponíveis nos tamanhos médio (6 fatias) e grande (8 fatias).",
                "Metade e metade disponível pelo preço da pizza mais cara.",
                "Borda recheada tem custo adicional de R$ 8,00.",
                "Pedido mínimo para delivery: R$ 35,00.",
            ],
        }
    elif category in MENU:
        result = {"category": category, "items": MENU[category]}
    else:
        return {
            "type": "function_call_output",
            "name": "get_menu",
            "output": {"error": f"Categoria '{category}' não encontrada. Use: all, tradicionais, especiais, doces, bebidas, bordas."},
        }

    return {
        "type": "function_call_output",
        "name": "get_menu",
        "output": result,
    }


if __name__ == "__main__":
    raise SystemExit(run(handler))
