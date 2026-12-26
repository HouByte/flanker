import { Icon } from "./Icons";

interface WindowControlsProps {
  maximised: boolean;
  onMinimise: () => void;
  onToggleMaximise: () => void;
  onClose: () => void;
}

export function WindowControls({
  maximised,
  onMinimise,
  onToggleMaximise,
  onClose,
}: WindowControlsProps) {
  return (
    <div className="window-controls" role="group" aria-label="窗口控制">
      <button
        className="window-control"
        type="button"
        aria-label="最小化窗口"
        title="最小化"
        onClick={onMinimise}
      >
        <Icon name="window-minimise" size={14} />
      </button>
      <button
        className="window-control"
        type="button"
        aria-label={maximised ? "还原窗口" : "最大化窗口"}
        title={maximised ? "还原" : "最大化"}
        onClick={onToggleMaximise}
      >
        <Icon name={maximised ? "window-restore" : "window-maximise"} size={14} />
      </button>
      <button
        className="window-control window-control-close"
        type="button"
        aria-label="关闭窗口"
        title="关闭到托盘"
        onClick={onClose}
      >
        <Icon name="close" size={14} />
      </button>
    </div>
  );
}
