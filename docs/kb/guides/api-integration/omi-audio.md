---
title: Omi audio service (omiAudio)
summary: Serve the Omi backend's self-hosted audio protocol from Argos, so Omi needs no omi-audio container.
category: guides
tags: [omi, audio, speech-to-text, tts, diarization, websocket]
config_keys: [omiAudio, omiAudio.listen, omiAudio.url, omiAudio.apiKey, omiAudio.sttModel, omiAudio.ttsModel, omiAudio.embedModel, omiAudio.speakerMatch]
updated: 2026-12-13
---

# Omi audio service

The Omi backend sends its self-hosted audio to one URL (`OMI_AUDIO_URL`) in its
own protocol: a live WebSocket (`/v3/stream`), file transcription
(`/v1/transcribe`, `/v2/transcribe`), speaker embeddings (`/v2/embedding`) and
speech (`/v1/tts`). With `omiAudio` set, Argos answers that protocol itself on a
second port. The voice detection and speaker tracking run in Argos; the models
are ordinary Argos models, called through Argos's own API, so they load on
demand, are scheduled, and show in the logs under the app name.

```yaml
omiAudio:
  listen: ":8082"                 # restart Argos after changing this
  apiKey: "${env.OMI_AUDIO_KEY}"  # an Argos key the model calls use
  sttModel: whisper-1             # any speech-to-text model or alias
  ttsModel: tts-1
  ttsVoice: af_heart
  embedModel: speaker-embed       # answers POST /upstream/<model>/embed
```

Then in Omi: `OMI_AUDIO_URL=http://argos:8082`.

## What goes wrong

- **The port is open to anyone who can reach it.** Omi sends no key, so the
  listener checks none. Don't publish it outside the Docker network.
- **401 or "model not found" in the log**: `apiKey` is missing or the key may
  not use that model. Calls go through `url` (the public port) like any app's.
- **Everyone is SPEAKER_00**: `embedModel` is empty or failing. The model must
  answer `POST /upstream/<model>/embed` (multipart `file`) with
  `{"embedding": [...]}`. Voice profiles Omi stored are only comparable with
  embeddings from the same model.
- **Non-WAV uploads fail**: other formats are converted with ffmpeg, which the
  image only has when built with `ARGOS_FFMPEG=1`.
- `listen` changes need a restart; the other keys apply on reload, to streams
  opened after it.
