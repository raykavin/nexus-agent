# Telegram Example

This example runs a Telegram bot that forwards messages to this API.
It uses `github.com/go-telegram/bot`.

Current flow:

- Uses only `POST /chat` (no `/chat/stream`).
- While waiting for the API response, it sends `ChatActionTyping` periodically
  to show "typing..." in Telegram.
- Accepts text, photo, and audio input (voice/audio).
- For photo/audio, it downloads the Telegram file and sends it to the API in
  the `media` field as base64.

## Prerequisites

1. Main server running (default `http://localhost:3000`)
2. Telegram bot token (BotFather)

## Run

```bash
export TELEGRAM_BOT_TOKEN="<your_token>"
go run ./examples/telegram
```

## Main flags

```bash
go run ./examples/telegram \
  -server http://localhost:3000 \
  -poll-timeout 30 \
  -initial-data '{"protocol":"telegram","name":"Telegram User","phone":""}'
```

Flags:

- `-token`: Telegram token (optional if `TELEGRAM_BOT_TOKEN` is set)
- `-server`: chat API base URL
- `-poll-timeout`: Telegram long-poll timeout in seconds
- `-initial-data`: value sent as `history[0].input`
- `-tts`: forwards `tts=true` to the API

## Telegram commands

- `/start`: initial message and history reset
- `/reset`: clears conversation history

## Notes

- History is kept in memory per `chat_id`.
- Telegram message-size limits are handled with automatic splitting.
- The example downloads up to 20MB per media file.
