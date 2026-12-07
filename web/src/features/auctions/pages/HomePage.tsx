import { Badge, LayerCard, Text } from '@cloudflare/kumo';

export function HomePage() {
  return (
    <div className="grid gap-6">
      <div className="grid gap-1.5">
        <div className="flex items-center gap-2">
          <Text as="h1" variant="heading2">
            BidFlow workspace
          </Text>
          <Badge variant="outline">Initialized</Badge>
        </div>
        <Text variant="secondary">
          Project skeleton is ready for authentication, real-time bidding, and settlement modules.
        </Text>
      </div>

      <LayerCard className="ring-kumo-line px-5 py-4 shadow-sm ring">
        <div className="grid gap-1.5">
          <Text as="h2" variant="heading3">
            Initialized modules
          </Text>
          <Text variant="secondary">
            Go Gin API and Worker, golang-migrate SQL schema, Docker Compose with Nginx and
            SeaweedFS, and React with Kumo UI.
          </Text>
        </div>
      </LayerCard>
    </div>
  );
}
