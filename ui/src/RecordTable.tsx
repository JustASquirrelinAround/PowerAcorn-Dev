import { Table } from '@radix-ui/themes'
import type { ReactNode } from 'react'

export default function RecordTable({ heading, columns, rows, empty }: {
  heading: string
  columns: string[]
  rows: { id: string; cells: ReactNode[] }[]
  empty?: string
}) {
  return <table className="record-table" role="table" aria-labelledby={heading}>
    <Table.Header role="rowgroup"><Table.Row role="row">
      {columns.map(column => <Table.ColumnHeaderCell key={column} role="columnheader">{column}</Table.ColumnHeaderCell>)}
    </Table.Row></Table.Header>
    <Table.Body role="rowgroup">
      {!rows.length && <Table.Row role="row"><Table.Cell role="cell" colSpan={columns.length} className="record-empty">{empty}</Table.Cell></Table.Row>}
      {rows.map(({ id, cells }) => <Table.Row key={id} role="row">
        <Table.RowHeaderCell role="rowheader">{cells[0]}</Table.RowHeaderCell>
        {columns.slice(1).map((column, index) => <Table.Cell key={column} role="cell">
          <span className="record-label" aria-hidden="true">{column}</span>
          <span>{cells[index + 1]}</span>
        </Table.Cell>)}
      </Table.Row>)}
    </Table.Body>
  </table>
}
