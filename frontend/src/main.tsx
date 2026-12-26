import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import {
  windowChrome,
  type WindowPlatform,
} from "./app/windowChrome";
import "./styles.css";

const rootElement = document.getElementById("root");
if (!rootElement) {
  throw new Error("Root element was not found");
}

async function mount(root: HTMLElement) {
  let platform: WindowPlatform = "other";
  try {
    platform = await windowChrome.platform();
  } catch {
    platform = "other";
  }
  createRoot(root).render(
    <StrictMode>
      <App initialPlatform={platform} />
    </StrictMode>,
  );
}

void mount(rootElement);
