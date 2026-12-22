import { useNavigate } from '@tanstack/react-router'
import { useEffect } from 'react'

/** Moving from Railway is a page now (features/railway); opening it as a dialog goes there. */
export function ImportRailwayDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const navigate = useNavigate()
  useEffect(() => {
    if (!open) return
    onOpenChange(false)
    void navigate({ to: '/import/railway' })
  }, [open, onOpenChange, navigate])
  return null
}
