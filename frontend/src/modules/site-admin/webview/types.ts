export interface WebviewDeleteRequest {
  title: string
  itemName: string
  description: string
  onConfirm: () => Promise<void>
}
