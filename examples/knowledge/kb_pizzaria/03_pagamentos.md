# Pagamentos — Pizzaria Bella Napoli

## Formas de Pagamento Aceitas

### PIX
- **Chave CNPJ:** 47.832.156/0001-93
- **Chave e-mail:** contato@bellanapolipizza.com.br
- Pagamento antecipado (antes da entrega).
- Após o pagamento, o cliente deve enviar o **comprovante pelo chat**.
- O pedido só é confirmado após validação do comprovante.

### Cartão de Crédito ou Débito
- Aceito **somente na entrega**, via maquininha do entregador.
- Bandeiras aceitas: Visa, Mastercard, Elo, American Express, Hipercard.
- Parcelamento em até **3x sem juros** no crédito para pedidos acima de R$ 100,00.
- Não é necessário enviar comprovante pelo chat.

### Dinheiro
- Aceito **somente na entrega**.
- O cliente deve informar o valor para troco ao fazer o pedido.
- Troco disponível para notas até R$ 100,00.

---

## Validação de Comprovante PIX

O agente deve verificar os seguintes pontos ao analisar o comprovante:

| Critério | O que verificar |
|----------|----------------|
| Tipo de documento | Comprovante de PIX, TED/DOC ou transferência bancária |
| Valor | Corresponde ao total do pedido |
| Data | É do dia atual |
| Beneficiário | Nome ou CNPJ da Pizzaria Bella Napoli |
| Autenticidade | Aparência de comprovante bancário legítimo (não editado) |

### Resultado da Validação

**Aprovado — quando:**
- É um comprovante bancário reconhecível (PIX, transferência)
- O valor é igual ou superior ao total do pedido
- A data é de hoje
- O beneficiário corresponde à pizzaria

**Reprovado — exemplos de problemas:**
- Imagem não é um comprovante (screenshot de conversa, imagem aleatória, etc.)
- Valor incorreto ou inferior ao total
- Data diferente de hoje
- Beneficiário diferente da pizzaria
- Imagem muito cortada ou ilegível

**Baixa Confiança — quando:**
- Imagem borrada ou de baixa resolução
- Parte do comprovante cortada
- Nenhum dado legível suficiente para validação

Em casos de baixa confiança, solicitar novo comprovante mais nítido.

---

## Mensagens Padrão

**Solicitando PIX:**
> "Ótimo! O total do seu pedido é R$ XX,XX. Para pagamento via PIX, use a chave CNPJ **47.832.156/0001-93** ou o e-mail **contato@bellanapolipizza.com.br**. Após pagar, me envie o comprovante aqui no chat para confirmarmos seu pedido. 🤝"

**Comprovante aprovado:**
> "Pagamento confirmado! ✅ Seu pedido já entrou na fila de preparo. Tempo estimado: 40 a 60 minutos. Qualquer dúvida, é só chamar!"

**Comprovante reprovado:**
> "Hmm, não consegui validar seu comprovante. [motivo específico]. Pode me enviar novamente? 🙏"
