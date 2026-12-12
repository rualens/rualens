import { channelIcons, channelKindLabel, type ChannelKind } from '../lib/channels'
import { cn } from '../lib/utils'

/** ChannelIcon shows the icon of a kind of channel, or the logo of its chat service. */
export function ChannelIcon({ kind, className, label }: { kind: ChannelKind; className?: string; label?: boolean }) {
  const icon = channelIcons[kind]
  const name = label ? channelKindLabel(kind) : undefined
  if (typeof icon === 'string') {
    return <img src={icon} alt={name ?? ''} className={cn('object-contain', className)} />
  }
  const Icon = icon
  return <Icon className={className} aria-label={name} aria-hidden={!label || undefined} />
}
