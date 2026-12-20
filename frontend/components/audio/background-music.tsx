'use client';

import { Volume1, Volume2, VolumeX } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { withPublicPath } from '@/shared/paths/public-path';

const TRACK_TITLE = 'Memories in Soft Light';
const STORAGE_KEY = 'background-music:settings';
const DEFAULT_VOLUME = 0.5;
const DEFAULT_MUTED = true;

type MusicSettings = {
  muted: boolean;
  volume: number;
};

function readSettings(): MusicSettings {
  if (typeof window === 'undefined') {
    return { muted: DEFAULT_MUTED, volume: DEFAULT_VOLUME };
  }
  try {
    const saved = JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? 'null') as
      | Partial<MusicSettings>
      | null;
    const volume =
      typeof saved?.volume === 'number'
        ? Math.min(1, Math.max(0, saved.volume))
        : DEFAULT_VOLUME;
    return {
      muted: DEFAULT_MUTED,
      volume,
    };
  } catch {
    return { muted: DEFAULT_MUTED, volume: DEFAULT_VOLUME };
  }
}

function writeSettings(settings: MusicSettings) {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(settings));
  } catch {
    // Storage can be unavailable in privacy-restricted browser contexts.
  }
}

export default function BackgroundMusic() {
  const audioRef = useRef<HTMLAudioElement>(null);
  const hydratedRef = useRef(false);
  const [volume, setVolume] = useState(DEFAULT_VOLUME);
  const [muted, setMuted] = useState(DEFAULT_MUTED);

  useEffect(() => {
    const settings = readSettings();
    const audio = audioRef.current;
    if (!audio) return;
    setVolume(settings.volume);
    setMuted(settings.muted);
    audio.volume = settings.volume;
    audio.muted = settings.muted;
    if (settings.muted) audio.pause();
    hydratedRef.current = true;

    // Start fetching after initial rendering. Playback still needs user input.
    const warm = () => { audio.preload = 'auto'; };
    if (typeof window.requestIdleCallback === 'function') {
      const idle = window.requestIdleCallback(warm, { timeout: 2500 });
      return () => window.cancelIdleCallback(idle);
    }
    const timer = window.setTimeout(warm, 1500);
    return () => window.clearTimeout(timer);
  }, []);

  useEffect(() => {
    const audio = audioRef.current;
    if (audio) {
      audio.volume = volume;
      audio.muted = muted;
      if (muted) audio.pause();
    }
    if (hydratedRef.current) writeSettings({ muted, volume });
  }, [muted, volume]);

  const togglePlayback = () => {
    const audio = audioRef.current;
    if (!audio) return;
    if (muted) {
      audio.muted = false;
      setMuted(false);
      void audio.play().catch(() => {
        // Playback can still be blocked by the browser's media policy.
      });
      return;
    }
    audio.pause();
    audio.muted = true;
    setMuted(true);
  };

  return (
    <div className="background-music" aria-label={`背景音乐：${TRACK_TITLE}`}>
      {/* This is non-speech background music; captions do not apply. */}
      {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
      <audio
        ref={audioRef}
        className="background-music__audio"
        src={withPublicPath('/audio/memories-in-soft-light.mp3')}
        loop
        preload="none"
        aria-label={TRACK_TITLE}
      />
      <button
        className="background-music__toggle"
        type="button"
        aria-label={muted ? `取消静音：${TRACK_TITLE}` : `静音：${TRACK_TITLE}`}
        aria-pressed={muted}
        title={TRACK_TITLE}
        onClick={togglePlayback}
      >
        {muted || volume === 0 ? (
          <VolumeX aria-hidden="true" />
        ) : volume < 0.5 ? (
          <Volume1 aria-hidden="true" />
        ) : (
          <Volume2 aria-hidden="true" />
        )}
      </button>
      <label className="background-music__volume">
        <span className="sr-only">背景音乐音量</span>
        <input
          type="range"
          min="0"
          max="1"
          step="0.01"
          value={volume}
          aria-label={`调节背景音乐音量：${TRACK_TITLE}`}
          onChange={(event) => setVolume(Number(event.target.value))}
        />
      </label>
    </div>
  );
}
