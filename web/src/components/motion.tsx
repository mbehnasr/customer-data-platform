"use client";

// Motion primitives. Everything animated in the console goes through here so
// that two rules hold everywhere by construction:
//
//   1. prefers-reduced-motion is always respected — the hooks below collapse
//      durations to zero rather than each caller remembering to check.
//   2. Motion communicates, it doesn't decorate. See docs/design/UI_UX_ROADMAP.md:
//      animate arrivals (a new live event, a panel opening, a toast), never a
//      data refetch. A number that jumps on every poll makes the app feel
//      unstable.
import { AnimatePresence, motion, useReducedMotion, type Transition } from "motion/react";
import { type ReactNode, useEffect, useRef, useState } from "react";

export { AnimatePresence, motion };

/** House transition: quick, ease-out, and flat when reduced motion is on. */
export function useTransition(duration = 0.18): Transition {
  const reduce = useReducedMotion();
  return { duration: reduce ? 0 : duration, ease: [0.22, 1, 0.36, 1] };
}

/** Fades + lifts content in. Use for panels and cards appearing. */
export function FadeIn({
  children,
  delay = 0,
  className = "",
}: {
  children: ReactNode;
  delay?: number;
  className?: string;
}) {
  const reduce = useReducedMotion();
  const transition = useTransition();
  return (
    <motion.div
      className={className}
      initial={{ opacity: 0, y: reduce ? 0 : 6 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ ...transition, delay: reduce ? 0 : delay }}
    >
      {children}
    </motion.div>
  );
}

/** Staggers children in — for stat tiles and grids on first paint. */
export function Stagger({
  children,
  className = "",
  step = 0.05,
}: {
  children: ReactNode;
  className?: string;
  step?: number;
}) {
  const reduce = useReducedMotion();
  return (
    <motion.div
      className={className}
      initial="hidden"
      animate="show"
      variants={{
        hidden: {},
        show: { transition: { staggerChildren: reduce ? 0 : step } },
      }}
    >
      {children}
    </motion.div>
  );
}

/** A child of <Stagger>. */
export function StaggerItem({ children, className = "" }: { children: ReactNode; className?: string }) {
  const reduce = useReducedMotion();
  const transition = useTransition();
  return (
    <motion.div
      className={className}
      variants={{
        hidden: { opacity: 0, y: reduce ? 0 : 8 },
        show: { opacity: 1, y: 0, transition },
      }}
    >
      {children}
    </motion.div>
  );
}

/**
 * Counts up to a value on FIRST render only. Subsequent changes (polling,
 * refetches) snap, because animating them would turn routine updates into
 * visual noise — the console polls every few seconds.
 */
export function CountUp({ value, className = "" }: { value: number; className?: string }) {
  const reduce = useReducedMotion();
  const [shown, setShown] = useState(reduce ? value : 0);
  const animated = useRef(false);

  useEffect(() => {
    if (animated.current || reduce) {
      setShown(value);
      return;
    }
    animated.current = true;
    if (value <= 0) {
      setShown(value);
      return;
    }
    const duration = 550;
    const start = performance.now();
    let raf = 0;
    const tick = (now: number) => {
      const t = Math.min(1, (now - start) / duration);
      // ease-out cubic
      setShown(Math.round(value * (1 - Math.pow(1 - t, 3))));
      if (t < 1) raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [value, reduce]);

  return <span className={`tabular-nums ${className}`}>{shown.toLocaleString()}</span>;
}
