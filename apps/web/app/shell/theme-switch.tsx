"use client";

import { useEffect, useState } from "react";
import { parseTheme, resolveTheme, THEME_KEY, type Theme } from "../../lib/theme";

function storedTheme(): Theme | null {
  try {
    return parseTheme(localStorage.getItem(THEME_KEY));
  } catch {
    return null; // Storage blocked: the system setting decides.
  }
}

/** Two buttons, Light and Dark; the one in use is pressed. Neither is pressed before scripts run. */
export function ThemeSwitchView({
  theme,
  onChoose,
}: {
  theme: Theme | null;
  onChoose: (theme: Theme) => void;
}) {
  return (
    <div className="theme-switch" role="group" aria-label="Theme">
      {(["light", "dark"] as const).map((option) => (
        <button
          key={option}
          type="button"
          aria-pressed={theme === option}
          onClick={() => onChoose(option)}
        >
          {option === "light" ? "Light" : "Dark"}
        </button>
      ))}
    </div>
  );
}

export function ThemeSwitch() {
  const [theme, setTheme] = useState<Theme | null>(null);

  useEffect(() => {
    // Show which theme is in use, and keep up when the system setting changes with no choice stored.
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const sync = () => setTheme(resolveTheme(storedTheme(), media.matches));
    sync();
    media.addEventListener("change", sync);
    return () => media.removeEventListener("change", sync);
  }, []);

  function choose(next: Theme) {
    document.documentElement.dataset.theme = next;
    try {
      localStorage.setItem(THEME_KEY, next);
    } catch {
      // Storage blocked: the choice lasts until the page reloads.
    }
    setTheme(next);
  }

  return <ThemeSwitchView theme={theme} onChoose={choose} />;
}
