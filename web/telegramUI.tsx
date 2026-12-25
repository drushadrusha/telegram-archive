import paths from "./tgico.json";
import { Animated } from "./media";

// Telegram Web K tgico glyphs have a 1024-unit em and an upward Y axis.
export function Icon({
  name,
  size = 24,
}: {
  name: keyof typeof paths;
  size?: number;
}) {
  return (
    <svg
      aria-hidden="true"
      width={size}
      height={size}
      viewBox="0 0 1024 1024"
      fill="currentColor"
    >
      <path transform="translate(0 1024) scale(1 -1)" d={paths[name]} />
    </svg>
  );
}

export function Sticker({
  name,
}: {
  name:
    "Folders_1" | "UtyanStories" | "TwoFactorSetupMonkeyIdle" | "UtyanSearch";
}) {
  return (
    <div className="appSticker" aria-hidden="true">
      <Animated src={import.meta.env.BASE_URL + "webk/" + name + ".tgs"} once />
    </div>
  );
}
