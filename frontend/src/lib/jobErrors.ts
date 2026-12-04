// Job error codes sent by the backend (JobHost.error_code, JobEvent.error_code).

export type ErrorTone = "red" | "amber" | "sky" | "gray";

export interface ErrorInfo {
  /** Short text for badges and lists. */
  label: string;
  /** One sentence for the output sheet. */
  hint: string;
  tone: ErrorTone;
}

const table: Record<string, ErrorInfo> = {
  UNREACHABLE: {
    label: "Unreachable",
    hint: "The host did not answer on the SSH port. It can be off or on another network.",
    tone: "red",
  },
  AUTH_FAILED: {
    label: "Login failed",
    hint: "The host refused the manage account password.",
    tone: "red",
  },
  HOST_KEY_CHANGED: {
    label: "Host key changed",
    hint: "The SSH key of this host is not the key saved before. The machine can be reinstalled, or it is another machine.",
    tone: "amber",
  },
  SUDO_BAD_PASSWORD: {
    label: "sudo: bad password",
    hint: "sudo refused the password.",
    tone: "red",
  },
  SUDO_DENIED: {
    label: "sudo denied",
    hint: "The manage account is not allowed to use sudo on this host.",
    tone: "red",
  },
  TARGET_USER_MISSING: {
    label: "Target user missing",
    hint: "The target account does not exist on this host.",
    tone: "amber",
  },
  SCP_MISSING: {
    label: "scp missing",
    hint: "The scp program is not installed on this host.",
    tone: "amber",
  },
  UNSAFE_PATH: {
    label: "Unsafe path",
    hint: "The path is outside the target home folder or is not allowed.",
    tone: "amber",
  },
  TOO_LARGE: {
    label: "Too large",
    hint: "The data is larger than the size limit.",
    tone: "amber",
  },
  CONFLICT: {
    label: "File conflict",
    hint: "A file already exists and the conflict mode is Fail.",
    tone: "amber",
  },
  NOT_A_FOLDER: {
    label: "Not a folder",
    hint: "A part of the destination path is a file, not a folder. Remove or rename it, or pick another destination.",
    tone: "amber",
  },
  TIMEOUT: {
    label: "Timeout",
    hint: "The host did not finish in time.",
    tone: "red",
  },
  CANCELLED: {
    label: "Cancelled",
    hint: "The job was cancelled.",
    tone: "gray",
  },
  REMOTE_ERROR: {
    label: "Remote error",
    hint: "A command on the host failed. See the output.",
    tone: "red",
  },
};

/** Text and color for an error code. Unknown codes are shown as they are. */
export function describeError(code: string): ErrorInfo {
  return table[code] ?? { label: code || "Error", hint: "Unknown error code.", tone: "red" };
}

export const toneClass: Record<ErrorTone, string> = {
  red: "text-red-400",
  amber: "text-amber-400",
  sky: "text-sky-400",
  gray: "text-muted-foreground",
};

/** These errors stop the whole job and lock the manage account again. */
export function isPasswordError(code: string): boolean {
  return code === "AUTH_FAILED" || code === "SUDO_BAD_PASSWORD";
}
