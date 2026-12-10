import { afterEach, describe, expect, test } from "bun:test";
import { playQrisSound, QRIS_TONES, qrisSoundOn, setQrisSound } from "./qris-sound";

function memory(): Storage {
  const m = new Map<string, string>();
  return {
    getItem: (k) => m.get(k) ?? null,
    setItem: (k, v) => void m.set(k, v),
    removeItem: (k) => void m.delete(k),
    clear: () => m.clear(),
    key: () => null,
    length: 0,
  } as Storage;
}

describe("qris sound (device setting qris_sound)", () => {
  test("is on until the device switches it off, and back on again", () => {
    const s = memory();
    expect(qrisSoundOn(s)).toBe(true);
    setQrisSound(false, s);
    expect(qrisSoundOn(s)).toBe(false);
    setQrisSound(true, s);
    expect(qrisSoundOn(s)).toBe(true);
  });

  test("blocked storage keeps the default and never throws", () => {
    const blocked = {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("blocked");
      },
      removeItem: () => {
        throw new Error("blocked");
      },
    };
    expect(qrisSoundOn(blocked)).toBe(true);
    expect(() => setQrisSound(false, blocked)).not.toThrow();
  });

  describe("playing", () => {
    const g = globalThis as { AudioContext?: unknown; localStorage?: unknown };
    const before = { ctx: g.AudioContext, ls: g.localStorage };
    afterEach(() => {
      g.AudioContext = before.ctx;
      g.localStorage = before.ls;
    });

    function fakeAudio(): { tones: number[] } {
      const seen = { tones: [] as number[] };
      class FakeParam {
        setValueAtTime() {}
        exponentialRampToValueAtTime() {}
      }
      g.AudioContext = class {
        state = "running";
        currentTime = 0;
        destination = {};
        resume() {}
        createGain() {
          return { gain: new FakeParam(), connect() {} };
        }
        createOscillator() {
          const o = {
            frequency: {
              set value(v: number) {
                seen.tones.push(v);
              },
            },
            connect() {},
            start() {},
            stop() {},
          };
          return o;
        }
      };
      return seen;
    }

    test("two short tones, and nothing when the setting is off", () => {
      g.localStorage = memory();
      const seen = fakeAudio();
      playQrisSound();
      expect(seen.tones).toEqual([...QRIS_TONES]);
      setQrisSound(false);
      playQrisSound();
      expect(seen.tones.length).toBe(2);
    });

    test("no audio support: silent, no error", () => {
      g.localStorage = memory();
      g.AudioContext = undefined;
      expect(() => playQrisSound()).not.toThrow();
    });
  });
});
