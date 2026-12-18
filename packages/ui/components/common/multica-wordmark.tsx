import { cn } from "../../lib/utils";

interface MulticaWordmarkProps extends React.ComponentProps<"span"> {
  /**
   * Write the letters along their centre lines and spin the star onto the i
   * (M1, ~2s), starting after this many ms. Omit for the static mark.
   */
  writeDelayMs?: number;
  /** Accessible name; the drawn letters carry no text. */
  title?: string;
}

/**
 * The Ripplan wordmark. Colour follows `currentColor`; height follows `className`
 * (1em default).
 */
export function MulticaWordmark({
  writeDelayMs: _writeDelayMs,
  title = "Ripplan",
  className,
  ...props
}: MulticaWordmarkProps) {
  return (
    <span
      role="img"
      aria-label={title}
      className={cn(
        "inline-block h-[1em] shrink-0 font-semibold leading-none tracking-tight",
        className,
      )}
      {...props}
    >
      Ripplan
    </span>
  );
}
