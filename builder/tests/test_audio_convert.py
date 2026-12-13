"""audio_convert.to_wav: real audio converts; a playlist or concat list that would read other files is refused."""
import shutil
import subprocess

import pytest

from src import audio_convert

FFMPEG = shutil.which("ffmpeg")
pytestmark = pytest.mark.skipif(not FFMPEG, reason="ffmpeg not installed")


def _mp3(tmp_path):
    out = tmp_path / "a.mp3"
    subprocess.run([FFMPEG, "-loglevel", "error", "-y", "-f", "lavfi", "-i", "sine=d=1", str(out)], check=True)
    return out


def test_AudioConvert_plain_audio_becomes_wav(tmp_path):
    wav = audio_convert.to_wav(_mp3(tmp_path).read_bytes(), FFMPEG)
    assert wav[:4] == b"RIFF" and len(wav) > 1000


def test_AudioConvert_playlists_cannot_read_other_files(tmp_path):
    secret = _mp3(tmp_path)
    concat = f"ffconcat version 1.0\nfile '{secret}'\n".encode()
    hls = f"#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\nfile://{secret}\n#EXT-X-ENDLIST\n".encode()
    for upload in (concat, hls):
        with pytest.raises(ValueError):
            audio_convert.to_wav(upload, FFMPEG)
