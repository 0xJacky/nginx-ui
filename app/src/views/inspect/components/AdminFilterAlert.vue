<template>
  <AAlert
    class="mb-4"
    show-icon
    type="info"
    :title="$gettext('Only administrators can filter by path and user agent')"
    :description="$gettext('Remove that filter above to see the traffic.')"
  />
</template>
