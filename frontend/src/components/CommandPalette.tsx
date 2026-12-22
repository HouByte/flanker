import {
  useEffect,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
} from "react";
import type { IconName } from "./Icons";
import { Icon } from "./Icons";

export interface CommandPaletteCommand {
  id: string;
  label: string;
  group: string;
  icon: IconName;
  keywords?: string;
  run: () => void;
}

interface CommandPaletteProps {
  open: boolean;
  commands: CommandPaletteCommand[];
  onClose: () => void;
}

const LIST_ID = "command-palette-list";

interface PaletteDialogProps {
  commands: CommandPaletteCommand[];
  onClose: () => void;
}

function PaletteDialog({ commands, onClose }: PaletteDialogProps) {
  const [query, setQuery] = useState("");
  const [selectedIndex, setSelectedIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  const normalizedQuery = query.trim().toLocaleLowerCase();
  const filtered = commands.filter((command) => {
    const haystack = `${command.label} ${command.group} ${command.keywords ?? ""}`.toLocaleLowerCase();
    return haystack.includes(normalizedQuery);
  });
  const activeIndex =
    filtered.length === 0 ? -1 : Math.min(selectedIndex, filtered.length - 1);
  const optionId = (index: number) => `command-palette-option-${index}`;

  const execute = (command: CommandPaletteCommand) => {
    onClose();
    command.run();
  };

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      onClose();
      return;
    }
    if (event.key === "ArrowDown") {
      event.preventDefault();
      if (filtered.length > 0) {
        setSelectedIndex((activeIndex + 1) % filtered.length);
      }
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      if (filtered.length > 0) {
        setSelectedIndex((activeIndex - 1 + filtered.length) % filtered.length);
      }
      return;
    }
    if (event.key === "Tab") {
      event.preventDefault();
      inputRef.current?.focus();
      return;
    }
    if (event.key === "Enter" && activeIndex >= 0) {
      event.preventDefault();
      event.stopPropagation();
      const command = filtered[activeIndex];
      if (command) {
        execute(command);
      }
    }
  };

  return (
    <div
      className="command-palette"
      role="presentation"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) {
          onClose();
        }
      }}
      onKeyDown={handleKeyDown}
    >
      <div
        className="command-palette-box"
        role="dialog"
        aria-modal="true"
        aria-labelledby="command-palette-title"
      >
        <h2 id="command-palette-title" className="sr-only">
          命令面板
        </h2>
        <div className="command-input-row">
          <Icon name="search" size={16} />
          <input
            ref={inputRef}
            type="text"
            role="combobox"
            aria-label="搜索页面、设置或布局操作"
            aria-autocomplete="list"
            aria-expanded="true"
            aria-controls={LIST_ID}
            aria-activedescendant={activeIndex >= 0 ? optionId(activeIndex) : undefined}
            placeholder="搜索页面、设置或布局操作…"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value);
              setSelectedIndex(0);
            }}
          />
        </div>

        <div id={LIST_ID} className="command-list" role="listbox" aria-label="可用命令">
          {filtered.length === 0 ? (
            <div className="command-empty">没有匹配的命令</div>
          ) : (
            filtered.map((command, index) => (
              <button
                key={command.id}
                id={optionId(index)}
                className={`command-option${index === activeIndex ? " is-selected" : ""}`}
                type="button"
                role="option"
                tabIndex={-1}
                aria-selected={index === activeIndex}
                onMouseEnter={() => setSelectedIndex(index)}
                onClick={() => execute(command)}
              >
                <Icon name={command.icon} size={15} />
                <span className="command-option-label">{command.label}</span>
                <span className="command-option-group">{command.group}</span>
              </button>
            ))
          )}
        </div>

        <div className="command-hint">
          <span>↑↓ 选择</span>
          <span>Enter 执行</span>
          <span>Esc 关闭</span>
        </div>
      </div>
    </div>
  );
}

export function CommandPalette({ open, commands, onClose }: CommandPaletteProps) {
  if (!open) {
    return null;
  }

  return <PaletteDialog commands={commands} onClose={onClose} />;
}
