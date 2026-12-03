import type { ComponentProps } from 'react';
import { X } from 'lucide-react';

import { DialogClose, DialogContent } from '@/components/ui/dialog';
import { SheetClose, SheetContent } from '@/components/ui/sheet';

const closeButtonClassName = 'absolute top-4 right-4 z-20 rounded-sm opacity-70 ring-offset-background transition-opacity hover:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 disabled:pointer-events-none';

export function LocalizedDialogContent({
  children, closeLabel, ...props
}: ComponentProps<typeof DialogContent> & { closeLabel: string }) {
  return (
    <DialogContent {...props} showCloseButton={false}>
      {children}
      <DialogClose aria-label={closeLabel} className={closeButtonClassName}>
        <X aria-hidden="true" className="size-4" />
      </DialogClose>
    </DialogContent>
  );
}

export function LocalizedSheetContent({
  children, closeLabel, ...props
}: ComponentProps<typeof SheetContent> & { closeLabel: string }) {
  return (
    <SheetContent {...props} showCloseButton={false}>
      {children}
      <SheetClose aria-label={closeLabel} className={closeButtonClassName}>
        <X aria-hidden="true" className="size-4" />
      </SheetClose>
    </SheetContent>
  );
}
