import PocketBase from 'pocketbase'

const baseUrl = import.meta.env.VITE_API_URL || window.location.origin

export const pb = new PocketBase(baseUrl)
