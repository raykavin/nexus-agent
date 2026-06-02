# WhatsApp Web Example

This example runs a WhatsApp Web client that forwards messages to this API.
It uses `go.mau.fi/whatsmeow`.

Current flow:

- Uses only `POST /chat` (no `/chat/stream`).
- While waiting for the API response, it sends typing presence (`composing`) in WhatsApp.
- Accepts text, image, and audio input.
- For image/audio, it downloads WhatsApp media and sends it to the API in the
  `media` field as base64.

## Prerequisites

1. Main server running (default `http://localhost:3000`)
2. WhatsApp account to pair using QR code

## Run

```bash
go run ./examples/whatsapp
```

On the first run, a QR code is shown in the terminal to pair with WhatsApp on your phone.

## Main flags

```bash
go run ./examples/whatsapp \
  -server http://localhost:3000 \
  -db examples/whatsapp/whatsapp.db \
  -initial-data '{"protocol":"whatsapp","name":"WhatsApp User","phone":""}'
```

Flags:

- `-server`: chat API base URL
- `-db`: path to the SQLite file used to persist the WhatsApp Web session
- `-initial-data`: value sent as `history[0].input`
- `-tts`: forwards `tts=true` to the API

## WhatsApp commands

- `/start`: initial message and history reset
- `/reset`: clears conversation history

## Notes

- History is kept in memory per chat (`jid`).
- The example download limit is 20MB per media file.
- The WhatsApp Web session is persisted in the SQLite file configured by `-db`.
