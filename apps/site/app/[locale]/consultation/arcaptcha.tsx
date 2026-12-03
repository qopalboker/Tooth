"use client";

import type { Locale } from "@bita/ui";
import Script from "next/script";
import { useEffect, useRef, useState } from "react";

type Widget = {
  render: (container: HTMLElement, options: {
    site_key: string;
    lang: Locale;
    callback: (token: string) => void;
    expired_callback: () => void;
    chlexpired_callback: () => void;
    error_callback: () => void;
  }) => string | number;
  destroy?: (widgetID: string | number) => void;
};

const widgetScript = "https://nwidget.arcaptcha.ir/1/api.js";

export function ArCaptcha({ locale, siteKey, onToken }: {
  locale: Locale;
  siteKey: string;
  onToken: (token: string) => void;
}) {
  const container = useRef<HTMLDivElement>(null);
  const [scriptReady, setScriptReady] = useState(false);
  const [unavailable, setUnavailable] = useState(false);

  useEffect(() => {
    if (!scriptReady) return;
    const arcaptcha = (window as Window & { arcaptcha?: Widget }).arcaptcha;
    const target = container.current;
    if (!target) return;
    let active = true;
    let id: string | number | undefined;
    const updateToken = (token: string) => {
      if (active && target.isConnected) onToken(token);
    };
    const renderFrame = window.requestAnimationFrame(() => {
      try {
        if (!arcaptcha) {
          setUnavailable(true);
          return;
        }
        id = arcaptcha.render(target, {
          site_key: siteKey,
          lang: locale,
          callback: updateToken,
          expired_callback: () => updateToken(""),
          chlexpired_callback: () => updateToken(""),
          error_callback: () => updateToken(""),
        });
      } catch {
        setUnavailable(true);
      }
    });
    return () => {
      active = false;
      window.cancelAnimationFrame(renderFrame);
      if (id !== undefined) arcaptcha?.destroy?.(id);
    };
  }, [locale, onToken, scriptReady, siteKey]);

  return <>
    <Script src={widgetScript} onReady={() => setScriptReady(true)} onError={() => setUnavailable(true)} />
    <div ref={container} />
    {unavailable && <p role="alert">{locale === "fa"
      ? "چالش امنیتی بارگیری نشد. برای تلاش دوباره صفحه را بازخوانی کنید."
      : "The security challenge could not load. Reload the page to try again."}</p>}
  </>;
}
