import { Check } from "lucide-react";
import styles from "./wallpaper.module.css";

const choices = [
  "Auto",
  "Day",
  "Night",
  "Classic",
  "Daisies",
  "Meadow",
  "Sunrise",
] as const;
type Background = (typeof choices)[number];

export function readWallpaper(): Background {
  return choices.find((name) => name === localStorage.wallpaper) ?? "Auto";
}

export function Wallpaper({ value }: { value: Background }) {
  return (
    <div
      aria-hidden="true"
      className={styles.backdrop}
      data-wallpaper={value}
    />
  );
}

export function WallpaperPicker({
  value,
  choose,
}: {
  value: Background;
  choose: (name: Background) => void;
}) {
  function select(name: Background) {
    localStorage.wallpaper = name;
    choose(name);
  }
  return (
    <section aria-label="Chat background">
      <div className={styles.heading}>
        <h3>Chat background</h3>
        <button aria-pressed={value === "Auto"} onClick={() => select("Auto")}>
          {value === "Auto" && <Check />} Match theme
        </button>
      </div>
      <div className={styles.grid}>
        {choices
          .filter((name) => name !== "Auto")
          .map((name) => (
            <button
              key={name}
              aria-pressed={value === name}
              onClick={() => select(name)}
            >
              <span className={styles.tile} data-wallpaper={name}>
                {value === name && <Check />}
              </span>
              {name}
            </button>
          ))}
      </div>
    </section>
  );
}
