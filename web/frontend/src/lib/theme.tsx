import { createContext, useContext, useEffect, useState, type ReactNode } from "react";

export type Theme = "light" | "dark" | "system";

type Glass = "clear" | "soft" | "solid";

interface ThemeContextValue {
  glass: Glass;
  setGlass: (glass: Glass) => void;
  theme: Theme;
  setTheme: (theme: Theme) => void;
  resolvedTheme: "light" | "dark";
}

const ThemeContext = createContext<ThemeContextValue | null>(null);

function getSystemTheme(): "light" | "dark" {
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState<Theme>(() => {
    try {
      const stored = localStorage.getItem("theme");
      if (stored === "light" || stored === "dark" || stored === "system") return stored;
    } catch {
      // ignore storage errors
    }
    return "system";
  });

  const [glass, setGlass] = useState<Glass>(() => {
    try {
      const value = localStorage.getItem("qinghe.glass");
      if (value === "soft" || value === "solid") return value;
    } catch {
      // 隐私模式下使用默认效果。
    }
    return "clear";
  });

  useEffect(() => {
    document.documentElement.dataset.glass = glass;
    try {
      localStorage.setItem("qinghe.glass", glass);
    } catch {
      // 存储不可用时，本次访问仍然可以切换。
    }
  }, [glass]);

  const [systemTheme, setSystemTheme] = useState<"light" | "dark">(getSystemTheme);

  useEffect(() => {
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const handler = (e: MediaQueryListEvent) => {
      setSystemTheme(e.matches ? "dark" : "light");
    };
    mq.addEventListener("change", handler);
    return () => mq.removeEventListener("change", handler);
  }, []);

  const resolvedTheme: "light" | "dark" = theme === "system" ? systemTheme : theme;

  useEffect(() => {
    const root = document.documentElement;
    if (resolvedTheme === "dark") {
      root.classList.add("dark");
    } else {
      root.classList.remove("dark");
    }
  }, [resolvedTheme]);

  function setTheme(next: Theme) {
    setThemeState(next);
    try {
      localStorage.setItem("theme", next);
    } catch {
      // ignore storage errors
    }
  }

  return (
    <ThemeContext.Provider value={{ theme, setTheme, resolvedTheme, glass, setGlass }}>
      {children}
    </ThemeContext.Provider>
  );
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) throw new Error("useTheme must be used within ThemeProvider");
  return ctx;
}
