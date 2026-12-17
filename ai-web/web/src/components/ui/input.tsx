import * as React from 'react'
import { cn } from '@/lib/utils'

const field =
  'w-full font-sans rounded-md border border-field bg-white px-3 text-[13px] text-ink placeholder:text-muted-ink focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-primary disabled:cursor-not-allowed disabled:bg-wash disabled:opacity-70'

export function Input({ className, ...props }: React.InputHTMLAttributes<HTMLInputElement>) {
  return <input className={cn(field, 'h-9', className)} {...props} />
}

export function Textarea({ className, ...props }: React.TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea className={cn(field, 'min-h-20 py-2', className)} {...props} />
}
