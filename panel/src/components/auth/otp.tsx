"use client";

import { useRef, type ClipboardEvent, type KeyboardEvent } from "react";

import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";

interface OtpInputProps {
  value: string;
  onChange: (next: string) => void;
  length?: number;
  disabled?: boolean;
  invalid?: boolean;
}

export function OtpInput({
  value,
  onChange,
  length = 6,
  disabled = false,
  invalid = false,
}: OtpInputProps) {
  const refs = useRef<Array<HTMLInputElement | null>>([]);
  const digits = Array.from({ length }, (_, idx) => value[idx] ?? "");

  const focusIndex = (idx: number) => {
    const target = Math.max(0, Math.min(length - 1, idx));
    refs.current[target]?.focus();
  };

  const setDigit = (idx: number, raw: string) => {
    const clean = raw.replace(/\D/g, "");
    if (!clean) {
      const chars = Array.from({ length }, (_, i) => (i === idx ? " " : digits[i] || " "));
      onChange(chars.join("").trimEnd());
      return;
    }
    const chars = Array.from({ length }, (_, i) => digits[i] || " ");
    for (let offset = 0; offset < clean.length && idx + offset < length; offset += 1) {
      chars[idx + offset] = clean[offset] ?? " ";
    }
    onChange(chars.join("").trimEnd());
    focusIndex(idx + clean.length);
  };

  const handleKeyDown = (idx: number, e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Backspace" && !digits[idx] && idx > 0) {
      e.preventDefault();
      focusIndex(idx - 1);
    } else if (e.key === "ArrowLeft" && idx > 0) {
      e.preventDefault();
      focusIndex(idx - 1);
    } else if (e.key === "ArrowRight" && idx < length - 1) {
      e.preventDefault();
      focusIndex(idx + 1);
    }
  };

  const handlePaste = (e: ClipboardEvent<HTMLInputElement>) => {
    const pasted = e.clipboardData.getData("text").replace(/\D/g, "").slice(0, length);
    if (!pasted) return;
    e.preventDefault();
    onChange(pasted);
    focusIndex(pasted.length - 1);
  };

  return (
    <div className="flex items-center gap-2" role="group" aria-label="One-time verification code">
      {digits.map((digit, idx) => (
        <Input
          key={idx}
          ref={(el) => {
            refs.current[idx] = el;
          }}
          type="text"
          inputMode="numeric"
          autoComplete={idx === 0 ? "one-time-code" : "off"}
          maxLength={length}
          value={digit.trim()}
          disabled={disabled}
          aria-invalid={invalid}
          aria-label={`Digit ${idx + 1}`}
          onChange={(e) => setDigit(idx, e.target.value)}
          onKeyDown={(e) => handleKeyDown(idx, e)}
          onPaste={handlePaste}
          className={cn(
            "h-11 w-full text-center font-mono text-base tabular-nums",
            invalid && "border-destructive",
          )}
        />
      ))}
    </div>
  );
}
