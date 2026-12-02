import { useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

/** Confirm a dangerous action by typing a phrase (for example the classroom name). */
export function TypeToConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  phrase,
  confirmLabel,
  onConfirm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  phrase: string;
  confirmLabel: string;
  onConfirm: () => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        {open && (
          <Inner
            title={title}
            description={description}
            phrase={phrase}
            confirmLabel={confirmLabel}
            onCancel={() => onOpenChange(false)}
            onConfirm={() => {
              onOpenChange(false);
              onConfirm();
            }}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function Inner({
  title,
  description,
  phrase,
  confirmLabel,
  onCancel,
  onConfirm,
}: {
  title: string;
  description: string;
  phrase: string;
  confirmLabel: string;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const [text, setText] = useState("");
  const ok = text === phrase;
  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (ok) onConfirm();
      }}
    >
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
      </DialogHeader>
      <Label htmlFor="confirm-phrase">
        Type <span className="font-mono font-semibold">{phrase}</span> to confirm
      </Label>
      <Input
        id="confirm-phrase"
        autoFocus
        autoComplete="off"
        value={text}
        onChange={(e) => setText(e.target.value)}
      />
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="destructive" disabled={!ok}>
          {confirmLabel}
        </Button>
      </DialogFooter>
    </form>
  );
}
