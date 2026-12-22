import { Icon } from "./Icons";

export interface ToastItem {
  id: number;
  message: string;
}

interface ToastRegionProps {
  toasts: ToastItem[];
  onDismiss: (id: number) => void;
}

export function ToastRegion({ toasts, onDismiss }: ToastRegionProps) {
  if (toasts.length === 0) {
    return null;
  }
  return (
    <div className="toast-region" aria-live="polite" aria-atomic="false">
      {toasts.map((toast) => (
        <div key={toast.id} className="toast" role="status">
          <span className="status-dot" aria-hidden="true" />
          <span className="toast-message">{toast.message}</span>
          <button
            className="toast-dismiss"
            type="button"
            aria-label="关闭提示"
            onClick={() => onDismiss(toast.id)}
          >
            <Icon name="close" size={12} />
          </button>
        </div>
      ))}
    </div>
  );
}
