// Stand-in for photos/videos we don't have yet. Each one says what should go
// there so whoever shoots the media knows the shot and the aspect ratio.
// Replace with <Image> or <video> once the real asset is in /public.

type MediaPlaceholderProps = {
  kind?: "photo" | "video"
  label: string
  hint?: string
  className?: string
  dark?: boolean
}

export default function MediaPlaceholder({
  kind = "photo",
  label,
  hint,
  className = "",
  dark = false,
}: MediaPlaceholderProps) {
  return (
    <div
      className={`relative flex flex-col items-center justify-center gap-3 overflow-hidden rounded-3xl border-2 border-dashed text-center p-6 ${
        dark
          ? "border-white/20 bg-white/5 text-white/70"
          : "border-gray-300 bg-gray-100 text-gray-500"
      } ${className}`}
    >
      {kind === "video" ? (
        <svg viewBox="0 0 24 24" className="h-12 w-12" fill="none" stroke="currentColor" strokeWidth={1.5}>
          <circle cx="12" cy="12" r="10" />
          <path d="M10 8.5v7l6-3.5-6-3.5z" fill="currentColor" stroke="none" />
        </svg>
      ) : (
        <svg viewBox="0 0 24 24" className="h-12 w-12" fill="none" stroke="currentColor" strokeWidth={1.5}>
          <rect x="3" y="5" width="18" height="14" rx="2" />
          <circle cx="8.5" cy="10" r="1.5" />
          <path d="M21 16l-5-5-8 8" />
        </svg>
      )}
      <div className="text-sm font-semibold uppercase tracking-wide">{label}</div>
      {hint && <div className="max-w-xs text-xs opacity-80">{hint}</div>}
    </div>
  )
}
