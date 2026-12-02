/**
 * TagTable Component
 * Table displaying Docker image tags with details
 */

import { useTranslation } from 'react-i18next';
import type { ReactNode } from 'react'
import { Table, TableBody, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Checkbox } from '@/components/ui/checkbox'
import { ArrowUpDown, ArrowUp, ArrowDown } from 'lucide-react'
import { Button } from '@/components/ui/button'

type SortField = 'tag' | 'size' | 'created'
type SortDirection = 'asc' | 'desc'

interface TagTableProps {
  children: ReactNode
  sortField: SortField | null
  sortDirection: SortDirection
  onSort: (field: SortField) => void
  // Selection header: only rendered when selection is available (admin/write).
  showSelectionColumn?: boolean
  allOnPageSelected?: boolean
  someOnPageSelected?: boolean
  onToggleSelectPage?: () => void
}

export function TagTable({
  children,
  sortField,
  sortDirection,
  onSort,
  showSelectionColumn = false,
  allOnPageSelected = false,
  someOnPageSelected = false,
  onToggleSelectPage,
}: TagTableProps) {
  const { t } = useTranslation();
  const getSortIcon = (field: SortField) => {
    if (sortField !== field) {
      return <ArrowUpDown className="ml-2 h-4 w-4" />
    }
    return sortDirection === 'asc' ? (
      <ArrowUp className="ml-2 h-4 w-4" />
    ) : (
      <ArrowDown className="ml-2 h-4 w-4" />
    )
  }

  return (
    <div className="border rounded-lg">
      <Table>
        <TableHeader>
          <TableRow>
            {showSelectionColumn && (
              <TableHead className="w-10 px-4">
                <Checkbox
                  checked={allOnPageSelected ? true : someOnPageSelected ? 'indeterminate' : false}
                  onCheckedChange={() => onToggleSelectPage?.()}
                  aria-label={t('tags.selectPage')}
                />
              </TableHead>
            )}
            <TableHead className="px-4">
              <Button variant="ghost" onClick={() => onSort('tag')} className="-ml-3 h-8 px-3">
                {t('tags.column')}
                {getSortIcon('tag')}
              </Button>
            </TableHead>
            <TableHead className="px-4">
              <Button variant="ghost" onClick={() => onSort('size')} className="-ml-3 h-8 px-3">
                {t('common.size')}
                {getSortIcon('size')}
              </Button>
            </TableHead>
            <TableHead className="px-4">
              <Button variant="ghost" onClick={() => onSort('created')} className="-ml-3 h-8 px-3">
                {t('common.created')}
                {getSortIcon('created')}
              </Button>
            </TableHead>
            <TableHead className="px-4">{t('common.digest')}</TableHead>
            <TableHead className="w-[260px] px-4">{t('common.architecture')}</TableHead>
            <TableHead className="px-4 text-right">{t('common.actions')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>{children}</TableBody>
      </Table>
    </div>
  )
}
