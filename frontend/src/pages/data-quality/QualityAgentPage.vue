<template>
  <!-- The capped reading column the section's other agent views use: the
       transcript and the rail share its full width instead of centering a
       fixed pair inside an uncapped page, which left a wide empty gutter on
       both sides on a large screen. -->
  <div class="mx-auto flex min-h-0 w-full max-w-[1400px] flex-col gap-3 xl:h-full">
    <QualityAgentHeader
      :agent-name="agentName"
      :agent-label="agent?.displayName || agentId"
      active="conversation"
      :hint="agent?.description || ''"
    >
      <template #status>
        <QualityAgentActivityBadge
          v-if="agent"
          :label="t(status.labelKey)"
          :variant="status.variant"
          :pulsing="statusPulses"
          :show-dot="status.kind !== 'lifecycle'"
          :hint="statusHint"
        />
      </template>
      <template #meta>
        <!-- Inline with the title, and only from xl up: the row already holds
             the trail, the heading, the status, the strip and the action, so the
             runtime's own detail text is the first thing a narrower window can
             drop before the strip has to wrap to a second line. It is also the
             part that changes length between polls. -->
        <span
          v-if="statusDetail"
          class="hidden max-w-md truncate align-bottom text-xs text-muted-foreground xl:inline-block"
          :title="statusDetail"
        >{{ statusDetail }}</span>
        <span
          v-if="backgroundLabel"
          class="hidden text-xs text-muted-foreground xl:inline"
        >{{ backgroundLabel }}</span>
      </template>
      <template #actions>
        <Button
          v-if="needsYouCount > 0"
          variant="outline"
          size="sm"
          class="xl:hidden"
          @click="scrollToAsks"
        >
          {{ t("qualityAgent.needsYouCount", { count: needsYouCount }) }}
        </Button>
        <Button
          v-if="(canManage || canChat) && agent && agent.state === QualityAgentState.ACTIVE"
          size="sm"
          :disabled="busy"
          @click="pause"
        >
          {{ t("qualityAgents.pause") }}
        </Button>
        <Button
          v-if="(canManage || canChat) && agent && (agent.state === QualityAgentState.PAUSED || agent.state === QualityAgentState.DRAFT)"
          size="sm"
          :disabled="busy"
          @click="start"
        >
          {{ t("qualityAgents.start") }}
        </Button>
      </template>
    </QualityAgentHeader>

    <Alert
      v-if="error"
      variant="destructive"
      class="shrink-0"
    >
      <AlertTriangle class="h-4 w-4" />
      <AlertDescription>{{ error }}</AlertDescription>
    </Alert>

    <div class="flex min-h-0 flex-1 flex-col">
      <PageState :loading="loading">
        <div
          v-if="!agent"
          class="rounded-lg border border-dashed p-8 text-center"
        >
          <p class="font-medium">{{ t("qualityAgent.missingTitle") }}</p>
          <p class="mt-1 text-sm text-muted-foreground">{{ t("qualityAgent.missingDescription") }}</p>
        </div>
        <div
          v-else
          class="flex min-h-0 flex-1 flex-col gap-4 xl:flex-row"
        >
          <Card class="flex h-[min(70vh,44rem)] min-h-0 flex-col overflow-hidden xl:h-auto xl:min-w-0 xl:flex-1">
            <CardContent class="flex min-h-0 flex-1 flex-col p-0">
              <div class="relative flex min-h-0 flex-1 flex-col">
                <div
                  :ref="bindScroller"
                  class="min-h-0 flex-1 overflow-y-auto overscroll-contain px-[max(1rem,calc((100%_-_52rem)/2))] pt-4 pb-3 [scrollbar-gutter:stable]"
                  :class="!pinned && visibleMessages.length > 0 ? 'pb-12' : ''"
                  tabindex="0"
                  role="region"
                  :aria-label="t('qualityAgent.conversationTitle')"
                  @scroll="onScroll"
                >
                  <div
                    ref="conversationTopSentinel"
                    aria-hidden="true"
                    class="h-px"
                  />
                  <!-- A fixed-height marker row: "load earlier" and the
                       start-of-history note swap without moving the rows below. -->
                  <div class="flex h-8 items-center justify-center">
                    <Button
                      v-if="conversationHasEarlier"
                      variant="outline"
                      size="sm"
                      :disabled="conversationLoadingEarlier"
                      @click="loadEarlierConversation"
                    >
                      <Loader2
                        v-if="conversationLoadingEarlier"
                        class="mr-2 h-4 w-4 animate-spin"
                      />
                      {{
                        conversationLoadingEarlier
                          ? t("qualityAgent.loadingEarlier")
                          : t("qualityAgent.loadEarlier")
                      }}
                    </Button>
                    <p
                      v-else-if="visibleMessages.length > 0"
                      class="text-xs text-muted-foreground"
                    >
                      {{ t("qualityAgent.conversationStart") }}
                    </p>
                  </div>
                  <p
                    v-if="conversationLoadEarlierError"
                    class="pb-2 text-center text-xs text-destructive"
                  >
                    {{ conversationLoadEarlierError }}
                  </p>
                  <p
                    v-if="chatLoading && messages.length === 0"
                    class="text-sm text-muted-foreground"
                  >
                    {{ t("common.loading") }}
                  </p>
                  <p
                    v-else-if="visibleMessages.length === 0"
                    class="text-sm text-muted-foreground"
                  >
                    {{ t("qualityAgent.conversationEmpty") }}
                  </p>
                  <template
                    v-for="(message, index) in visibleMessages"
                    :key="message.name"
                  >
                    <!-- A row outside the mounted window keeps only its measured
                         height; the renderer's placeholders keep the scroll
                         geometry continuous. -->
                    <div
                      v-if="conversationIsPlaceholder(index)"
                      :style="{ height: `${conversationWindowed.heightOf(message.name)}px` }"
                      aria-hidden="true"
                    />
                    <div
                      v-else
                      :ref="bindConversationRow(message)"
                      :data-conv-seq="message.seq.toString()"
                      class="flex flex-col gap-1 pb-3"
                      :class="[
                        message.role === QualityAgentMessageRole.USER ? 'items-end' : 'items-start',
                        conversationIsNew(message)
                          ? 'border-l-2 border-primary/40 pl-3 -ml-3'
                          : '',
                      ]"
                    >
                      <!-- Where this visit began: the first reply the owner had
                           not read. -->
                      <div
                        v-if="conversationDividerIndex === index"
                        class="mb-1 flex w-full items-center gap-3"
                        role="separator"
                      >
                        <span class="h-px flex-1 bg-primary/40" />
                        <span class="rounded-full bg-primary/10 px-2.5 py-0.5 text-[11px] font-medium text-primary">
                          {{ t("qualityAgent.newMessagesDivider") }}
                        </span>
                        <span class="h-px flex-1 bg-primary/40" />
                      </div>
                      <div class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                        <span>
                          {{ message.role === QualityAgentMessageRole.USER ? t("qualityAgent.you") : t("qualityAgent.agentReply") }}
                        </span>
                        <!-- A chat spans days, so the row says when the message was
                             sent; the exact stamp stays in the hover title. -->
                        <span
                          v-if="message.createTime"
                          :title="formatDateTime(message.createTime, locale)"
                        >
                          · {{ formatRelativeTime(message.createTime, locale) }}
                        </span>
                      </div>
                      <div
                        v-if="message.role === QualityAgentMessageRole.USER"
                        class="max-w-[85%]"
                      >
                        <QualityAgentAnswerBubble
                          v-if="isAskAnswer(message)"
                          :content="message.content"
                        />
                        <QualityAgentDismissBubble
                          v-else-if="isAskDismissal(message)"
                          :content="message.content"
                        />
                        <p
                          v-else
                          class="whitespace-pre-wrap break-words rounded-lg bg-primary px-3 py-2 text-sm text-primary-foreground"
                        >
                          {{ message.content }}
                        </p>
                      </div>
                      <div
                        v-else
                        class="max-w-full space-y-1 rounded-lg bg-muted px-3 py-2 text-sm"
                      >
                        <div
                          v-if="askForQuestionMessage(message)"
                          class="flex flex-wrap items-center gap-2"
                        >
                          <Badge variant="secondary">
                            {{ t("qualityAgent.questionBadge") }}
                          </Badge>
                          <Button
                            v-if="askForQuestionMessage(message)?.status === QualityAgentAskStatus.OPEN"
                            variant="link"
                            size="xs"
                            class="h-auto p-0 text-xs"
                            @click="scrollToQuestionAsk(message)"
                          >
                            {{ t("qualityAgent.answerInNeedsYou") }}
                          </Button>
                        </div>
                        <AsyncMarkdown
                          v-if="message.content"
                          mode="chat"
            demote-headings
                          :content="message.content"
                          :final="true"
                        />
                        <!-- A published report is a durable document, not message
                             text: the card is the way into its own preview page. -->
                        <QualityAgentDeliveredContent
                          :reports="message.reports"
                          :attachments="message.attachments"
                          @open="openPublishedReport"
                        />
                      </div>
                    </div>
                  </template>
                </div>
                <Button
                  v-if="!pinned && visibleMessages.length > 0"
                  variant="secondary"
                  size="sm"
                  class="absolute bottom-2 left-1/2 z-10 -translate-x-1/2 rounded-full shadow-e2"
                  @click="jumpToConversationLatest"
                >
                  <ArrowDown class="mr-1 h-3.5 w-3.5" />
                  {{
                    chatUnread > 0
                      ? t("qualityAgent.newMessages", { count: chatUnread })
                      : t("qualityAgent.jumpToLatest")
                  }}
                </Button>
              </div>

              <!-- A live region announces a change; a region created with its text is
                   often not announced at all, so this node stays mounted. -->
              <p
                class="sr-only"
                role="status"
                aria-live="polite"
              >
                {{ replying ? t("qualityAgent.activityReplying") : "" }}
              </p>
              <div
                v-if="replying"
                aria-hidden="true"
                class="flex items-center gap-2 px-4 py-2 text-xs text-muted-foreground"
              >
                <span
                  aria-hidden="true"
                  class="h-1.5 w-1.5 shrink-0 rounded-full bg-info motion-safe:animate-pulse"
                />
                {{ t("qualityAgent.activityReplying") }}
              </div>

              <div
                v-if="canChat"
                class="space-y-2 border-t [padding:1rem_max(1rem,calc((100%_-_52rem)/2))]"
              >
                <div
                  v-if="openAsks.length > 0"
                  class="flex flex-wrap items-center justify-between gap-2 rounded-md bg-warning-subtle/30 px-3 py-2 text-xs"
                >
                  <span>{{ t("qualityAgent.answerOpenQuestionsHint", { count: openAsks.length }) }}</span>
                  <Button
                    variant="link"
                    size="xs"
                    class="h-auto p-0 text-xs"
                    @click="scrollToAsks"
                  >
                    {{ t("qualityAgent.railNeedsYou") }}
                  </Button>
                </div>
                <div
                  v-if="replyableAsks.length > 0"
                  class="flex flex-wrap items-center gap-2 text-xs"
                >
                  <span class="text-muted-foreground">
                    {{ t("qualityAgent.replyingTo") }}
                  </span>
                  <Select
                    :model-value="replyAskName || 'none'"
                    @update:model-value="setReplyAsk"
                  >
                    <SelectTrigger
                      class="h-7 w-auto min-w-52 text-xs"
                      :aria-label="t('qualityAgent.replyingTo')"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="none">
                        {{ t("qualityAgent.replyToNone") }}
                      </SelectItem>
                      <SelectItem
                        v-for="ask in replyableAsks"
                        :key="ask.name"
                        :value="ask.name"
                      >
                        {{ ask.title || ask.question }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <Button
                    v-if="replyAsk"
                    variant="link"
                    size="xs"
                    class="h-auto p-0 text-xs"
                    @click="openReplyAskCard"
                  >
                    {{ t("qualityAgent.answerInNeedsYou") }}
                  </Button>
                </div>
                <p
                  v-if="chatError"
                  class="text-xs text-destructive"
                >
                  {{ chatError }}
                </p>
                <textarea
                  v-model="composer"
                  rows="3"
                  class="w-full resize-none rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                  :aria-label="t('qualityAgent.composerLabel')"
                  :placeholder="replyAsk ? t('qualityAgent.replyToPlaceholder') : t('qualityAgent.messagePlaceholder')"
                  :disabled="sending"
                  @keydown.enter.exact.prevent="onComposerEnter"
                />
                <div class="flex justify-end">
                  <Button
                    size="sm"
                    :disabled="sending || busy || composer.trim() === ''"
                    @click="send"
                  >
                    <Loader2
                      v-if="sending"
                      class="mr-2 h-4 w-4 animate-spin"
                    />
                    {{ sending ? t("qualityAgent.sending") : t("qualityAgent.send") }}
                  </Button>
                </div>
              </div>
              <div
                v-else
                class="border-t p-4"
              >
                <p
                  v-if="chatError"
                  class="mb-2 text-xs text-destructive"
                >
                  {{ chatError }}
                </p>
                <p class="text-xs text-muted-foreground">
                  {{ t("qualityAgent.readOnly") }}
                </p>
              </div>
            </CardContent>
          </Card>

          <aside class="grid items-start gap-3 md:grid-cols-2 xl:flex xl:min-h-0 xl:w-[280px] xl:shrink-0 xl:flex-col xl:items-stretch xl:overflow-y-auto 2xl:w-[340px]">
            <div
              ref="asksAnchor"
              class="shrink-0 scroll-mt-3"
            >
              <Card>
                <CardHeader
                  v-if="needsYouCount > 0"
                  class="border-b bg-warning-subtle/30"
                >
                  <div class="flex flex-wrap items-center gap-2">
                    <CardTitle class="text-base">{{ t("qualityAgent.railNeedsYou") }}</CardTitle>
                    <Badge variant="warning">
                      {{ needsYouCount }}
                    </Badge>
                  </div>
                  <CardDescription>
                    {{
                      pendingActionApprovals.length > 0
                        ? t("qualityAgent.needsYouHint")
                        : t("qualityAgent.asksHint")
                    }}
                  </CardDescription>
                </CardHeader>
                <div
                  v-else-if="approvalLoadError === ''"
                  class="flex flex-wrap items-baseline gap-2 px-6 pt-6 pb-2"
                >
                  <CardTitle class="text-base">{{ t("qualityAgent.railNeedsYou") }}</CardTitle>
                  <p class="text-sm text-muted-foreground">
                    {{ t("qualityAgent.asksEmpty") }}
                  </p>
                  <RouterLink
                    :to="approvalsRoute"
                    class="text-xs font-medium text-primary hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                  >
                    {{ t("qualityAgentApprovals.viewAll") }}
                  </RouterLink>
                </div>
                <!-- With nothing open the body still exists only when there is
                     something in it: approvals, history, a next page, or an
                     unread ask. -->
                <CardContent
                  v-if="
                    pendingActionApprovals.length > 0 ||
                    approvalError !== '' ||
                    approvalLoadError !== '' ||
                    openAsks.length > 0 ||
                    historyAsks.length > 0 ||
                    asksNextToken !== '' ||
                    asks.length > 0
                  "
                  class="space-y-2"
                  :class="needsYouCount > 0 ? 'pt-4' : 'pt-2'"
                >
                  <Alert
                    v-if="approvalLoadError || approvalError"
                    variant="destructive"
                  >
                    <AlertTriangle class="h-4 w-4" />
                    <AlertDescription class="break-words">{{ approvalLoadError || approvalError }}</AlertDescription>
                  </Alert>
                  <section
                    v-if="
                      pendingActionApprovals.length > 0 ||
                      approvalError !== '' ||
                      approvalLoadError !== ''
                    "
                    class="space-y-2"
                    :class="
                      openAsks.length > 0 || historyAsks.length > 0
                        ? 'border-b pb-3'
                        : ''
                    "
                  >
                    <div class="flex flex-wrap items-center justify-between gap-2">
                      <h3 class="text-sm font-medium">
                        {{ t("qualityAgentApprovals.sectionTitle") }}
                      </h3>
                      <RouterLink
                        :to="approvalsRoute"
                        class="text-xs font-medium text-primary hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                      >
                        {{ t("qualityAgentApprovals.viewAll") }}
                      </RouterLink>
                    </div>
                    <p class="text-xs text-muted-foreground">
                      {{ t("qualityAgentApprovals.sectionHint") }}
                    </p>
                    <p
                      v-if="
                        pendingActionApprovals.length > 0 &&
                        !canApproveActionApprovals
                      "
                      class="text-xs text-muted-foreground"
                    >
                      {{ t("qualityAgentApprovals.readOnlyHint") }}
                    </p>
                    <QualityAgentActionApprovalCard
                      v-for="approval in pendingActionApprovals"
                      :key="approval.name"
                      :approval="approval"
                      :can-approve="canApproveActionApprovals"
                      :busy="busy || approvalBusyName !== ''"
                      :pending-decision="
                        approvalBusyName === approval.name
                          ? approvalPendingDecision
                          : ''
                      "
                      @approve="approveActionApproval"
                      @deny="denyActionApproval"
                    />
                  </section>
                  <h3
                    v-if="
                      pendingActionApprovals.length > 0 &&
                      (openAsks.length > 0 ||
                        historyAsks.length > 0 ||
                        asksNextToken !== '' ||
                        asks.length > 0)
                    "
                    class="text-sm font-medium"
                  >
                    {{ t("qualityAgent.railQuestions") }}
                  </h3>
                  <QualityAgentAskCard
                    v-for="ask in openAsks"
                    :id="askAnchorID(ask)"
                    :key="ask.name"
                    :ask="ask"
                    :can-reply="canChat"
                    :can-approve="canApprove"
                    :busy="busy"
                    @reply="replyToAsk"
                    @dismiss="dismissAsk"
                    @approve="approveAsk"
                    @review="reviewAsk"
                  />
                  <Collapsible
                    v-if="historyAsks.length > 0"
                    class="border-t pt-3"
                  >
                    <CollapsibleTrigger class="group flex w-full items-center gap-2 rounded-md py-1 text-left text-sm font-medium hover:text-foreground">
                      <ChevronDown class="h-4 w-4 shrink-0 text-muted-foreground transition-transform group-data-[state=open]:rotate-180" />
                      <span>{{ t("qualityAgent.askHistory") }}</span>
                      <Badge variant="secondary">
                        {{ historyAsks.length }}
                      </Badge>
                      <span class="ml-auto text-xs font-normal text-muted-foreground">
                        {{ t("qualityAgent.askHistoryHint") }}
                      </span>
                    </CollapsibleTrigger>
                    <CollapsibleContent class="mt-2 space-y-2">
                      <QualityAgentAskCard
                        v-for="ask in historyAsks"
                        :id="askAnchorID(ask)"
                        :key="ask.name"
                        :ask="ask"
                        :can-reply="false"
                        :can-approve="false"
                        :busy="busy"
                      />
                    </CollapsibleContent>
                  </Collapsible>
                  <div
                    v-if="asksNextToken !== ''"
                    class="flex justify-center pt-2"
                  >
                    <Button
                      variant="outline"
                      size="sm"
                      :disabled="asksLoadingMore"
                      @click="loadMoreAsks"
                    >
                      {{ asksLoadingMore ? t("common.loading") : t("common.loadMore") }}
                    </Button>
                  </div>
                  <p
                    v-if="!canChat && asks.length > 0"
                    class="text-xs text-muted-foreground"
                  >
                    {{ t("qualityAgent.asksReadOnly") }}
                  </p>
                </CardContent>
              </Card>
            </div>

            <Card class="shrink-0">
              <div
                role="tablist"
                :aria-label="t('qualityAgent.railTabsLabel')"
                class="grid grid-cols-3 gap-1 border-b p-2"
              >
                <Button
                  v-for="(tab, index) in railTabs"
                  :id="railTabID(tab.id)"
                  :key="tab.id"
                  role="tab"
                  size="sm"
                  class="min-w-0 gap-1 px-2"
                  :variant="activeTab === tab.id ? 'secondary' : 'ghost'"
                  :aria-selected="activeTab === tab.id"
                  :aria-controls="
                    activeTab === tab.id ? railPanelID(tab.id) : undefined
                  "
                  :tabindex="activeTab === tab.id ? 0 : -1"
                  @click="activeTab = tab.id"
                  @keydown="onRailTabKeydown($event, index)"
                >
                  <span class="truncate">
                    {{ tab.count > 0 ? `${t(tab.label)} ${tab.count}` : t(tab.label) }}
                  </span>
                </Button>
              </div>
              <CardContent class="p-3">
                <div
                  v-if="activeTab === 'team'"
                  :id="railPanelID('team')"
                  role="tabpanel"
                  :aria-labelledby="railTabID('team')"
                  class="space-y-2"
                >
                  <p class="text-xs text-muted-foreground">
                    {{ t("qualityAgent.teamHint") }}
                  </p>
                  <div class="flex justify-end">
                    <Button
                      variant="outline"
                      size="sm"
                      as-child
                    >
                      <RouterLink :to="sessionsRoute">
                        {{ t("qualityAgent.workSessionsViewAll") }}
                      </RouterLink>
                    </Button>
                  </div>
                  <QualityAgentSubagentList
                    :sessions="sessions.slice(0, RAIL_ROSTER_LIMIT)"
                    :loading="sessionsLoading"
                    :error="sessionsError"
                    :session-route="sessionRoute"
                  />
                </div>

                <div
                  v-else-if="activeTab === 'reports'"
                  :id="railPanelID('reports')"
                  role="tabpanel"
                  :aria-labelledby="railTabID('reports')"
                  class="space-y-2"
                >
                  <p class="text-xs text-muted-foreground">
                    {{ t("qualityAgent.reportsHint") }}
                  </p>
                  <p
                    v-if="reports.length === 0"
                    class="text-sm text-muted-foreground"
                  >
                    {{ t("qualityAgent.reportsEmpty") }}
                  </p>
                  <div
                    v-for="report in reports"
                    :key="report.name"
                    class="rounded-md border px-2 py-2 text-sm"
                  >
                    <p class="font-medium">
                      {{ formatDateTime(report.periodStart, locale) }} – {{ formatDateTime(report.periodEnd, locale) }}
                    </p>
                    <p class="text-xs text-muted-foreground">
                      {{ t("qualityAgent.reportCounts", {
                        targets: report.targetCount,
                        rules: report.ruleCount,
                        failed: report.failedCount,
                        repaired: report.repairedCount,
                        waiting: report.escalatedCount + report.openCaseCount,
                      }) }}
                    </p>
                    <Button
                      variant="outline"
                      size="sm"
                      class="mt-1"
                      @click="openPatrolReport(report)"
                    >
                      {{ t("qualityAgent.reportView") }}
                    </Button>
                  </div>
                </div>

                <div
                  v-else-if="activeTab === 'cases'"
                  :id="railPanelID('cases')"
                  role="tabpanel"
                  :aria-labelledby="railTabID('cases')"
                  class="space-y-2"
                >
                  <p class="text-xs text-muted-foreground">
                    {{ t("qualityAgent.casesHint") }}
                  </p>
                  <Select
                    :model-value="caseFilter"
                    @update:model-value="setCaseFilter"
                  >
                    <SelectTrigger
                      class="h-7 w-auto min-w-36 text-xs"
                      :aria-label="t('qualityAgent.casesFilterLabel')"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem
                        v-for="option in caseFilterOptions"
                        :key="option.value"
                        :value="option.value"
                      >
                        {{ option.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <p
                    v-if="cases.length === 0"
                    class="text-sm text-muted-foreground"
                  >
                    {{ casesEmptyText }}
                  </p>
                  <ul
                    v-else
                    class="space-y-2"
                  >
                    <li
                      v-for="workItem in cases"
                      :key="workItem.name"
                      class="rounded-md border px-3 py-2"
                    >
                      <div class="flex flex-wrap items-center gap-2">
                        <QualityReferenceNumber :number="Number(workItem.checkRef?.number ?? 0)" />
                        <Badge :variant="qualityAgentCaseStateVariant(workItem.state)">
                          {{ t(qualityAgentCaseStateKey(workItem.state)) }}
                        </Badge>
                        <span
                          v-if="workItem.class"
                          class="text-xs uppercase text-muted-foreground"
                        >
                          {{ workItem.class }}
                        </span>
                        <span
                          class="ml-auto text-xs text-muted-foreground"
                          :title="formatDateTime(workItem.updateTime, locale)"
                        >
                          {{ formatRelativeTime(workItem.updateTime, locale) }}
                        </span>
                      </div>
                      <p class="mt-1 text-sm">
                        {{ workItem.summary }}
                      </p>
                      <div class="mt-1 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                        <span>
                          {{ t("qualityAgent.caseAttempts", {
                            attempts: workItem.attempts,
                            max: workItem.maxAttempts,
                          }) }}
                        </span>
                        <span>{{ targetScopeLabel(workItem.target?.path) }}</span>
                        <Button
                          variant="ghost"
                          size="sm"
                          class="ml-auto h-7 px-2 text-xs"
                          @click="openCaseDetail(workItem)"
                        >
                          {{ t("qualityAgent.caseOpenDetail") }}
                        </Button>
                      </div>
                    </li>
                  </ul>
                  <div
                    v-if="casesNextToken !== ''"
                    class="flex justify-center"
                  >
                    <Button
                      variant="outline"
                      size="sm"
                      :disabled="casesLoading"
                      @click="loadMoreCases"
                    >
                      {{ casesLoading ? t("common.loading") : t("common.loadMore") }}
                    </Button>
                  </div>
                </div>
              </CardContent>
            </Card>

            <Card class="shrink-0">
              <CardHeader class="border-b">
                <CardTitle class="text-base">{{ t("qualityAgent.statusTitle") }}</CardTitle>
              </CardHeader>
              <CardContent class="space-y-2 pt-4 text-sm">
                <div class="flex items-center justify-between">
                  <span class="text-muted-foreground">{{ t("qualityAgents.columnOwner") }}</span>
                  <span class="truncate">{{ agent?.ownerDisplayName || agent?.owner || "-" }}</span>
                </div>
                <div class="flex items-center justify-between">
                  <span class="text-muted-foreground">{{ t("qualityAgents.language") }}</span>
                  <span class="truncate">{{ agentLanguageLabel(agent?.language) }}</span>
                </div>
                <div class="flex items-center justify-between">
                  <span class="text-muted-foreground">{{ t("qualityAgents.columnDatabases") }}</span>
                  <span>{{ agent?.databases.length ?? 0 }}</span>
                </div>
                <div class="flex flex-wrap gap-1 pt-1">
                  <Badge
                    v-for="capability in agent?.capabilities ?? []"
                    :key="capability"
                    variant="secondary"
                  >
                    {{ capability }}
                  </Badge>
                </div>
                <div
                  v-if="agent?.adoptionStatus"
                  class="space-y-1 border-t pt-2 text-xs"
                >
                  <div class="flex items-center justify-between gap-2">
                    <span class="text-muted-foreground">{{ t("qualityAgent.adoptionStatusLabel") }}</span>
                    <span>
                      {{ t("qualityAgent.adoptionStatusSummary", {
                        adopted: agent.adoptionStatus.adoptedLast24h,
                        approved: agent.adoptionStatus.approvedLast24h,
                        failed: agent.adoptionStatus.failedLast24h,
                        pending: agent.adoptionStatus.pendingDraftCount,
                      }) }}
                    </span>
                  </div>
                  <p
                    v-if="agent.adoptionStatus.lastFailureReason"
                    class="break-words text-destructive"
                  >
                    {{ t("qualityAgent.adoptionLastFailure", {
                      reason: agent.adoptionStatus.lastFailureReason,
                    }) }}
                    <span v-if="agent.adoptionStatus.lastFailureTime">
                      · {{ formatDateTime(agent.adoptionStatus.lastFailureTime, locale) }}
                    </span>
                  </p>
                </div>
                <RouterLink
                  v-if="agent?.adoptionStatus"
                  :to="draftsRoute"
                  class="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                >
                  {{ draftsLinkLabel }}
                  <ChevronRight class="h-3.5 w-3.5" />
                </RouterLink>
                <div
                  v-if="canChat && agent?.capabilities.includes('adopt')"
                  class="flex items-center justify-between gap-2 border-t pt-2"
                >
                  <span class="text-muted-foreground">{{ t("qualityAgent.adoptionLabel") }}</span>
                  <Button
                    size="sm"
                    variant="outline"
                    :disabled="busy"
                    @click="toggleAdoption"
                  >
                    {{ adoptionEnabled ? t("qualityAgent.adoptionDisable") : t("qualityAgent.adoptionEnable") }}
                  </Button>
                </div>
                <Button
                  v-if="canApprove"
                  size="sm"
                  variant="secondary"
                  class="w-full"
                  :disabled="busy || (agent?.adoptionStatus?.pendingDraftCount ?? 0) === 0"
                  @click="adoptPending()"
                >
                  {{ t("qualityAgent.adoptPending") }}
                </Button>
              </CardContent>
            </Card>
          </aside>
        </div>
      </PageState>
    </div>

    <Dialog
      :open="caseDetailOpen"
      @update:open="caseDetailOpen = $event"
    >
      <DialogContent class="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{{ t("qualityAgent.caseDetailTitle") }}</DialogTitle>
        </DialogHeader>
        <QualityAgentCaseStory
          v-if="caseDetailCase"
          :agent-name="agentName"
          :open-case="caseDetailCase"
        />
      </DialogContent>
    </Dialog>

    <Dialog
      :open="reportOpen"
      @update:open="reportOpen = $event"
    >
      <DialogContent class="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{{ t("qualityAgent.reportDialogTitle") }}</DialogTitle>
        </DialogHeader>
        <AsyncMarkdown
          v-if="selectedReport?.bodyMarkdown"
          mode="chat"
            demote-headings
          :content="selectedReport.bodyMarkdown"
          :final="true"
        />
      </DialogContent>
    </Dialog>
  </div>
</template>

<script setup lang="ts">
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import {
  AlertTriangle,
  ArrowDown,
  ChevronDown,
  ChevronRight,
  Loader2,
} from "lucide-vue-next";
import {
  type ComponentPublicInstance,
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from "vue";
import { useI18n } from "vue-i18n";
import { useRoute, useRouter } from "vue-router";
import {
  adoptQualityAgentPendingSuggestions,
  getQualityAgent,
  getQualityAgentActivity,
  listQualityAgentAsksPage,
  listQualityAgentCases,
  listQualityAgentConversationMessages,
  listQualityAgentReports,
  listQualityAgentSessionsPage,
  pauseQualityAgent,
  sendQualityAgentMessage,
  setQualityAgentAdoption,
  startQualityAgent,
} from "@/api/data-quality";
import {
  approveQualityAgentActionApproval,
  denyQualityAgentActionApproval,
  listQualityAgentActionApprovals,
  QualityAgentActionApprovalStatus,
} from "@/api/quality-agent-im";
import { AsyncMarkdown } from "@/components/common/AsyncMarkdown";
import PageState from "@/components/common/PageState.vue";
import QualityAgentActionApprovalCard from "@/components/data-quality/QualityAgentActionApprovalCard.vue";
import QualityAgentActivityBadge from "@/components/data-quality/QualityAgentActivityBadge.vue";
import QualityAgentAnswerBubble from "@/components/data-quality/QualityAgentAnswerBubble.vue";
import QualityAgentAskCard from "@/components/data-quality/QualityAgentAskCard.vue";
import QualityAgentCaseStory from "@/components/data-quality/QualityAgentCaseStory.vue";
import QualityAgentDeliveredContent from "@/components/data-quality/QualityAgentDeliveredContent.vue";
import QualityAgentDismissBubble from "@/components/data-quality/QualityAgentDismissBubble.vue";
import QualityAgentHeader from "@/components/data-quality/QualityAgentHeader.vue";
import QualityAgentSubagentList from "@/components/data-quality/QualityAgentSubagentList.vue";
import QualityReferenceNumber from "@/components/data-quality/QualityReferenceNumber.vue";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useChatScroll } from "@/composables/useChatScroll";
import { useErrorMessage } from "@/composables/useErrorHandler";
import { usePolling } from "@/composables/usePolling";
import { useRowVisibility } from "@/composables/useRowVisibility";
import { useTranscriptReadPosition } from "@/composables/useTranscriptReadPosition";
import { useWindowedRows } from "@/composables/useWindowedRows";
import { notify } from "@/lib/notify";
import { useAuthStore } from "@/store/modules/auth";
import {
  type QualityAgent,
  type QualityAgentActivity,
  QualityAgentActivityState,
  QualityAgentAdoptionMode,
  type QualityAgentAnswer,
  QualityAgentAnswerSchema,
  type QualityAgentAsk,
  QualityAgentAskStatus,
  type QualityAgentCase,
  QualityAgentCaseState,
  QualityAgentMessageIntent,
  QualityAgentMessageRole,
  type QualityAgentReport,
  type QualityAgentSession,
  type QualityAgentSessionMessage,
  QualityAgentSessionRole,
  QualityAgentState,
} from "@/types/proto-es/v1/data_quality_service_pb";
import type { QualityAgentActionApproval } from "@/types/proto-es/v1/quality_agent_im_service_pb";
import type { Report } from "@/types/proto-es/v1/report_service_pb";
import { targetScopeLabel } from "@/utils/dataQuality";
import { formatDateTime, formatRelativeTime } from "@/utils/datetime";
import { errorCode } from "@/utils/error";
import {
  qualityAgentApprovalsRoute,
  qualityAgentAskTargetGuid,
  qualityAgentCanApproveActionApprovals,
  qualityAgentCaseStateKey,
  qualityAgentCaseStateVariant,
  qualityAgentDraftsRoute,
  qualityAgentName,
  qualityAgentSessionRoute,
  qualityAgentSessionsRoute,
} from "@/utils/qualityAgent";
import {
  qualityAgentIsReplying,
  qualityAgentStatus,
  qualityAgentStatusIsWorking,
  qualityAgentStatusPulses,
} from "@/utils/qualityAgentActivity";
import {
  countMessagesAfterSeq,
  lastTranscriptSeq,
  mergeTranscriptMessages,
  truncateText,
} from "@/utils/qualityAgentSession";
import { reportRoute } from "@/utils/report";

const { t, locale } = useI18n();
const route = useRoute();
const router = useRouter();
const { formatError } = useErrorMessage();
const authStore = useAuthStore();
const agent = ref<QualityAgent>();
const loading = ref(true);
const error = ref("");
const busy = ref(false);

const asks = ref<QualityAgentAsk[]>([]);
const asksNextToken = ref("");
const asksLoadingMore = ref(false);
const asksAnchor = ref<HTMLElement>();
const openAsks = computed(() =>
  asks.value.filter((ask) => ask.status === QualityAgentAskStatus.OPEN)
);
const historyAsks = computed(() =>
  asks.value.filter(
    (ask) =>
      ask.status === QualityAgentAskStatus.ANSWERED ||
      ask.status === QualityAgentAskStatus.RESOLVED ||
      ask.status === QualityAgentAskStatus.DISMISSED ||
      ask.status === QualityAgentAskStatus.CANCELLED
  )
);
const actionApprovals = ref<QualityAgentActionApproval[]>([]);
const pendingActionApprovals = computed(() =>
  actionApprovals.value.filter(
    (approval) => approval.status === QualityAgentActionApprovalStatus.PENDING
  )
);
const approvalError = ref("");
const approvalLoadError = ref("");
const approvalBusyName = ref("");
const approvalPendingDecision = ref<"" | "approve" | "deny">("");
// Action approvals are decided by the server: the page-level flag is the
// owner's viewer permission and each card also requires approval.canDecide.
const canApproveActionApprovals = computed(() =>
  qualityAgentCanApproveActionApprovals(agent.value)
);
const needsYouCount = computed(
  () => openAsks.value.length + pendingActionApprovals.value.length
);

// The agent's runtime status: the lead conversation's phase, not the fleet. The
// lifecycle badge stays for a paused/draft/disabled agent; an active one shows the
// phase, the runtime switch or its block.
const ACTIVITY_POLL_FAST_MS = 3000;
const ACTIVITY_POLL_IDLE_MS = 15000;

const activity = ref<QualityAgentActivity>();
const agentIsActive = computed(
  () => agent.value?.state === QualityAgentState.ACTIVE
);
const status = computed(() =>
  qualityAgentStatus({ state: agent.value?.state, activity: activity.value })
);
const statusPulses = computed(() => qualityAgentStatusPulses(status.value));
const statusIsWorking = computed(() =>
  qualityAgentStatusIsWorking(status.value)
);
const replying = computed(
  () => agentIsActive.value && qualityAgentIsReplying(status.value)
);
const backgroundLabel = computed(() => {
  // A paused or disabled agent does not poll; a count captured before the pause would
  // sit on the page forever, so the digest only renders while the runtime is on.
  if (!agentIsActive.value) {
    return "";
  }
  const count = activity.value?.runningSubagents ?? 0;
  return count > 0 ? t("qualityAgent.activityBackground", { count }) : "";
});
const statusDetail = computed(() => composeStatusDetail());
const statusHint = computed(() => composeStatusHint());

function composeStatusDetail(): string {
  const current = status.value;
  switch (current.kind) {
    case "blocked":
      return truncateText(activity.value?.blockedReason ?? "", 160);
    case "runtime-off":
      return t("qualityAgent.activityRuntimeOffHint");
    case "activity":
      switch (current.state) {
        case QualityAgentActivityState.THINKING:
          return current.turn > 0
            ? t("qualityAgent.activityTurn", { turn: current.turn })
            : "";
        case QualityAgentActivityState.ACTING:
          return current.detail;
        case QualityAgentActivityState.STALE:
          return t("qualityAgent.activityStaleHint");
        case QualityAgentActivityState.IDLE:
        case QualityAgentActivityState.UNSPECIFIED:
          return idleStatusDetail();
        default:
          return "";
      }
    default:
      return "";
  }
}

function composeStatusHint(): string {
  switch (status.value.kind) {
    case "blocked":
      return activity.value?.blockedReason ?? "";
    case "runtime-off":
      return t("qualityAgent.activityRuntimeOffHint");
    case "activity":
      return status.value.state === QualityAgentActivityState.STALE
        ? t("qualityAgent.activityStaleHint")
        : "";
    default:
      return "";
  }
}

/** The lead wakes on a new message; the review is a floor, not a promise. */
function idleStatusDetail(): string {
  const wakeOn = t("qualityAgent.activityWakeOnMessage");
  const wake = activity.value?.nextWakeTime;
  if (!wake) {
    return wakeOn;
  }
  return `${wakeOn} · ${t("qualityAgent.activityNextReview", {
    time: formatRelativeTime(wake, locale.value),
  })}`;
}

// The ask's message_seq is the transcript row that carried the question. Pairing on
// it marks the exact assistant message without guessing from message order.
const asksByMessageSeq = computed(() => {
  const bySeq = new Map<bigint, QualityAgentAsk>();
  for (const ask of asks.value) {
    if (ask.messageSeq > 0n) {
      bySeq.set(ask.messageSeq, ask);
    }
  }
  return bySeq;
});

function askForQuestionMessage(
  message: QualityAgentSessionMessage
): QualityAgentAsk | undefined {
  if (message.intent !== QualityAgentMessageIntent.QUESTION) {
    return undefined;
  }
  return asksByMessageSeq.value.get(message.seq);
}

function askAnchorID(ask: QualityAgentAsk): string {
  return `quality-agent-ask-${ask.name.split("/").pop() ?? ""}`;
}

function scrollToAsk(ask: QualityAgentAsk) {
  const element = document.getElementById(askAnchorID(ask));
  if (element) {
    element.scrollIntoView({ behavior: "smooth", block: "start" });
    return;
  }
  scrollToAsks();
}

function scrollToQuestionAsk(message: QualityAgentSessionMessage) {
  const ask = askForQuestionMessage(message);
  if (ask) {
    scrollToAsk(ask);
  }
}

// The composer may answer one single-question ask explicitly selected here. A batch
// stays card-only: one text box cannot address every part.
const replyAskName = ref("");
const replyableAsks = computed(() =>
  openAsks.value.filter((ask) => ask.questions.length <= 1)
);
const replyAsk = computed(() =>
  replyableAsks.value.find((ask) => ask.name === replyAskName.value)
);
watch(replyableAsks, (list) => {
  if (
    replyAskName.value !== "" &&
    !list.some((ask) => ask.name === replyAskName.value)
  ) {
    replyAskName.value = "";
  }
});

function setReplyAsk(value: unknown) {
  replyAskName.value =
    typeof value === "string" && value !== "none" ? value : "";
}

function openReplyAskCard() {
  const ask = replyAsk.value;
  if (ask) {
    scrollToAsk(ask);
  }
}
type RailTabID = "team" | "reports" | "cases";
// The rail previews the roster; the Team view is where the whole list lives.
const RAIL_ROSTER_LIMIT = 5;
const activeTab = ref<RailTabID>("team");
const railTabID = (id: RailTabID) => `rail-tab-${id}`;
const railPanelID = (id: RailTabID) => `rail-panel-${id}`;
// The strip declares tab roles, so it owes the keyboard contract: one stop for
// the strip, arrows/Home/End to move between tabs.
function onRailTabKeydown(event: KeyboardEvent, index: number) {
  const count = railTabs.value.length;
  const previous = (index - 1 + count) % count;
  const following = (index + 1) % count;
  const target =
    event.key === "Home"
      ? 0
      : event.key === "End"
        ? count - 1
        : event.key === "ArrowRight" || event.key === "ArrowDown"
          ? following
          : event.key === "ArrowLeft" || event.key === "ArrowUp"
            ? previous
            : -1;
  if (target < 0) {
    return;
  }
  event.preventDefault();
  const nextTab = railTabs.value[target];
  if (!nextTab) {
    return;
  }
  activeTab.value = nextTab.id;
  void nextTick(() => {
    document.getElementById(railTabID(nextTab.id))?.focus();
  });
}
const railTabs = computed<
  Array<{ id: RailTabID; label: string; count: number }>
>(() => [
  { id: "team", label: "qualityAgent.railTeam", count: sessions.value.length },
  {
    id: "reports",
    label: "qualityAgent.railReports",
    count: reports.value.length,
  },
  { id: "cases", label: "qualityAgent.railCases", count: cases.value.length },
]);
const cases = ref<QualityAgentCase[]>([]);
const caseDetailOpen = ref(false);
const caseDetailCase = ref<QualityAgentCase>();
const reports = ref<QualityAgentReport[]>([]);
const reportOpen = ref(false);
const selectedReport = ref<QualityAgentReport>();
const messages = ref<QualityAgentSessionMessage[]>([]);
const sessions = ref<QualityAgentSession[]>([]);
const sessionsLoading = ref(false);
const sessionsError = ref("");
const chatLoading = ref(true);
const chatError = ref("");
const composer = ref("");
const sending = ref(false);
const {
  scrollerRef,
  pinned,
  onScroll,
  scrollToLatest,
  settleAtLatest,
  settleAtElement,
  preserveAnchor,
} = useChatScroll();

/** Bind the pane through a function ref; the composable owns the ref itself. */
function bindScroller(element: Element | ComponentPublicInstance | null) {
  scrollerRef.value = element instanceof HTMLElement ? element : null;
}

const lastConversationSeq = computed(() => lastTranscriptSeq(messages.value));
let pollTimer: number | undefined;
let asksPollTimer: number | undefined;

const canManage = computed(() =>
  authStore.hasPermission("metaxisdata.dataQuality.agents.manage")
);
const canChat = computed(
  () =>
    agent.value !== undefined &&
    (agent.value.viewerPermissions?.canSendOwnerDm ??
      (agent.value.owner !== "" && agent.value.owner === authStore.user?.name))
);
const adoptionEnabled = computed(
  () =>
    agent.value?.adoption?.mode === QualityAgentAdoptionMode.ACTIVE ||
    agent.value?.adoption?.mode === QualityAgentAdoptionMode.PAUSED
);
// The owner or an administrator may approve the agent's drafts. The approval runs
// through the internal create path, so a member owner needs no rule-write
// permission; it is attributed to the approver and the autonomous ceiling is not
// charged.
const canApprove = computed(() => canChat.value || canManage.value);
const visibleMessages = computed(() =>
  messages.value.filter(
    (message) =>
      (message.role === QualityAgentMessageRole.USER ||
        message.role === QualityAgentMessageRole.ASSISTANT) &&
      // An assistant turn may deliver files or a published report with an empty
      // body: the attachment or report is the message, so it must stay visible.
      (message.content.trim() !== "" ||
        message.attachments.length > 0 ||
        message.reports.length > 0)
  )
);
const agentId = computed(() => String(route.params.agentId));
const agentName = computed(() =>
  qualityAgentName(String(route.params.workspace), agentId.value)
);
const approvalsRoute = computed(() =>
  qualityAgentApprovalsRoute(agentName.value)
);

// ---- owner conversation reading ----

/** The newest page: enough to fill the pane at first paint. */
const CONVERSATION_LATEST_PAGE_SIZE = 50;
/** Older history pages are bigger than the first paint; the chat is long-lived. */
const CONVERSATION_EARLIER_PAGE_SIZE = 100;
/** How close to the top of the pane the older-history request fires. */
const CONVERSATION_EARLIER_ROOT_MARGIN_PX = 200;
/** The gap the resumed reply keeps from the pane's top edge. */
const CONVERSATION_RESUME_OFFSET_PX = 12;

/** Whether the first landing has happened; read tracking starts after it. */
const conversationLanded = ref(false);
const conversationHasEarlier = ref(false);
const conversationLoadingEarlier = ref(false);
const conversationLoadEarlierError = ref("");
const conversationTopSentinel = ref<HTMLElement | null>(null);
let conversationEarlierObserver: IntersectionObserver | undefined;

/**
 * The owner's place in this conversation, remembered in this browser: the live
 * cursor is what the next visit resumes from, the open snapshot is where the
 * "new messages" line and the tint of the block that arrived since sit.
 */
const {
  readSeq: conversationReadSeq,
  openedAtSeq: conversationOpenedAtSeq,
  markVisible: markConversationVisible,
  markCaughtUp: markConversationCaughtUp,
} = useTranscriptReadPosition({
  sessionName: () => `${agentName.value}/conversation`,
  lastSeq: () => lastConversationSeq.value,
});

const conversationWindowed = useWindowedRows({
  scrollerRef,
  rowIds: () => visibleMessages.value.map((message) => message.name),
  // The first landing may put an unread reply at the top of the pane, so every
  // row mounts until it has measured the page; that also seeds the height memory
  // the window uses once it takes over.
  forceFullRender: () => !conversationLanded.value,
});

const conversationVisibility = useRowVisibility({
  root: () => scrollerRef.value,
  enabled: () => conversationLanded.value,
  onVisible: (seqs) => markConversationVisible(seqs),
});

const chatUnread = computed(() =>
  pinned.value
    ? 0
    : countMessagesAfterSeq(visibleMessages.value, conversationReadSeq.value)
);

const conversationDividerIndex = computed(() => {
  const watermark = conversationOpenedAtSeq.value;
  if (watermark <= 0n) {
    return -1;
  }
  return visibleMessages.value.findIndex((message) => message.seq > watermark);
});

/**
 * Reaching the newest reply is what marks the conversation read: the pane cannot
 * scroll further, so the owner has seen everything above it. Pausing inside the
 * unread block is not a read gesture — the line must still be there next visit.
 */
watch([pinned, lastConversationSeq], () => {
  if (conversationLanded.value && pinned.value) {
    markConversationCaughtUp();
  }
});

function conversationIsPlaceholder(index: number): boolean {
  const { start, end } = conversationWindowed.range.value;
  return index < start || index >= end;
}

/** A reply that arrived since the owner's previous visit. */
function conversationIsNew(message: QualityAgentSessionMessage): boolean {
  const watermark = conversationOpenedAtSeq.value;
  return watermark > 0n && message.seq > watermark;
}

/** Bumped by every newest-page read; an older page for it is then dropped. */
let conversationGeneration = 0;
const conversationBinders = new Map<
  string,
  (element: Element | ComponentPublicInstance | null) => void
>();

/** One stable template ref per reply: a fresh one would re-measure every row. */
function bindConversationRow(message: QualityAgentSessionMessage) {
  const cached = conversationBinders.get(message.name);
  if (cached) {
    return cached;
  }
  const register = conversationWindowed.rowRef(message.name);
  const visibility = conversationVisibility;
  let bound: Element | null = null;
  const binder = (target: Element | ComponentPublicInstance | null) => {
    const element = target instanceof Element ? target : null;
    if (bound === element) {
      return;
    }
    if (bound) {
      visibility.unobserve(bound);
    }
    bound = element;
    register(element);
    if (element !== null) {
      visibility.observe(element, message.seq);
    }
  };
  conversationBinders.set(message.name, binder);
  return binder;
}

/**
 * Append one reply the agent wrote for this owner without reloading the window.
 * The page may hold hundreds of older rows; a reload would drop them and move the
 * pane, while the sent message is exactly the row that appeared.
 */
function appendConversationMessage(message: QualityAgentSessionMessage): void {
  if (
    messages.value.some(
      (existing) =>
        existing.seq === message.seq || existing.name === message.name
    )
  ) {
    return;
  }
  messages.value = mergeTranscriptMessages(messages.value, [message]);
}

/** The element of the reply with this seq, once it is rendered. */
function conversationElement(seq: bigint): HTMLElement | null {
  return (
    scrollerRef.value?.querySelector<HTMLElement>(
      `[data-conv-seq="${seq.toString()}"]`
    ) ?? null
  );
}
const sessionsRoute = computed(() =>
  qualityAgentSessionsRoute(agentName.value)
);
const pendingDraftCount = computed(
  () => agent.value?.adoptionStatus?.pendingDraftCount ?? 0
);
// The status card carries the queue depth; the link says what the owner can do
// about it, and when nothing waits it opens the page on every status so the
// decided history is actually there.
const draftsRoute = computed(() =>
  pendingDraftCount.value > 0
    ? qualityAgentDraftsRoute(agentName.value)
    : qualityAgentDraftsRoute(agentName.value, "", "0")
);
const draftsLinkLabel = computed(() =>
  pendingDraftCount.value > 0
    ? t("qualityAgent.draftsReviewLink", { count: pendingDraftCount.value })
    : t("qualityAgent.draftsHistoryLink")
);

function sessionRoute(session: QualityAgentSession) {
  return qualityAgentSessionRoute(agentName.value, session.name);
}

/** On a stacked viewport the questions sit below the conversation; this brings
 * the queue back into view without turning the rail into a page header. */
function scrollToAsks() {
  asksAnchor.value?.scrollIntoView({ behavior: "smooth", block: "start" });
}

function agentLanguageLabel(language: string | undefined): string {
  switch (language) {
    case "zh-CN":
      return t("qualityAgents.languageChinese");
    case "en-US":
      return t("qualityAgents.languageEnglish");
    default:
      return t("qualityAgents.languageFollowOwner");
  }
}

async function loadAgent(showLoading = true) {
  if (showLoading) {
    loading.value = true;
  }
  error.value = "";
  try {
    agent.value = await getQualityAgent(agentName.value);
  } catch (err) {
    error.value = formatError(err);
  } finally {
    if (showLoading) {
      loading.value = false;
    }
  }
}

async function loadConversation() {
  const generation = ++conversationGeneration;
  chatLoading.value = true;
  chatError.value = "";
  try {
    const response = await listQualityAgentConversationMessages(
      agentName.value,
      { pageSize: CONVERSATION_LATEST_PAGE_SIZE }
    );
    if (generation !== conversationGeneration) {
      return;
    }
    messages.value = response.qualityAgentConversationMessages;
    conversationHasEarlier.value = response.nextPageToken !== "";
    await landConversation();
  } catch (err) {
    if (generation === conversationGeneration) {
      chatError.value = formatError(err);
    }
  } finally {
    if (generation === conversationGeneration) {
      chatLoading.value = false;
    }
  }
}

/**
 * Walk one page of older history above what is loaded. The anchor is the oldest
 * loaded seq, not an offset: a live reply appends rows, and an offset page would
 * shift under it.
 */
async function loadEarlierConversation() {
  if (!conversationHasEarlier.value || conversationLoadingEarlier.value) {
    return;
  }
  const oldest = messages.value[0]?.seq ?? 0n;
  if (oldest === 0n) {
    conversationHasEarlier.value = false;
    return;
  }
  conversationLoadingEarlier.value = true;
  conversationLoadEarlierError.value = "";
  const generation = conversationGeneration;
  try {
    const response = await listQualityAgentConversationMessages(
      agentName.value,
      {
        pageSize: CONVERSATION_EARLIER_PAGE_SIZE,
        beforeSeq: oldest,
      }
    );
    // A newest-page reload replaced the list while this page was in flight;
    // merging now would attach older rows to a list that no longer holds them.
    if (generation !== conversationGeneration) {
      return;
    }
    const older = response.qualityAgentConversationMessages;
    if (older.length === 0) {
      conversationHasEarlier.value = false;
      return;
    }
    conversationHasEarlier.value =
      older.length >= CONVERSATION_EARLIER_PAGE_SIZE;
    // Inserting above the viewport must not move what the owner is reading.
    await preserveAnchor(() => {
      messages.value = mergeTranscriptMessages(older, messages.value);
    });
    await nextTick();
    conversationWindowed.measure();
  } catch (err) {
    conversationLoadEarlierError.value = formatError(err);
  } finally {
    conversationLoadingEarlier.value = false;
  }
}

/**
 * Ask for older history when the owner reaches the top of the pane. The explicit
 * button above the conversation stays as the keyboard and fallback path.
 */
function setupConversationEarlierObserver() {
  conversationEarlierObserver?.disconnect();
  conversationEarlierObserver = undefined;
  const root = scrollerRef.value;
  const sentinel = conversationTopSentinel.value;
  if (!root || !sentinel || typeof IntersectionObserver === "undefined") {
    return;
  }
  conversationEarlierObserver = new IntersectionObserver(
    (entries) => {
      // An owner at the newest reply is not asking for history.
      if (
        pinned.value ||
        !conversationHasEarlier.value ||
        conversationLoadingEarlier.value
      ) {
        return;
      }
      if (entries.some((entry) => entry.isIntersecting)) {
        void loadEarlierConversation();
      }
    },
    { root, rootMargin: `${CONVERSATION_EARLIER_ROOT_MARGIN_PX}px 0px 0px 0px` }
  );
  conversationEarlierObserver.observe(sentinel);
}

watch(
  [
    scrollerRef,
    conversationTopSentinel,
    pinned,
    conversationLanded,
    conversationHasEarlier,
  ],
  setupConversationEarlierObserver,
  {
    flush: "post",
  }
);

async function loadSessions() {
  sessionsLoading.value = true;
  sessionsError.value = "";
  try {
    const page = await listQualityAgentSessionsPage({
      agent: agentName.value,
      role: QualityAgentSessionRole.SUBAGENT,
      pageSize: 8,
    });
    sessions.value = page.sessions;
  } catch (err) {
    sessionsError.value = formatError(err);
  } finally {
    sessionsLoading.value = false;
  }
}

async function loadAsks() {
  try {
    const [open, history] = await Promise.all([
      listQualityAgentAsksPage(agentName.value, {
        status: QualityAgentAskStatus.OPEN,
        pageSize: 50,
      }),
      listQualityAgentAsksPage(agentName.value, {
        statuses: [
          QualityAgentAskStatus.ANSWERED,
          QualityAgentAskStatus.RESOLVED,
          QualityAgentAskStatus.DISMISSED,
          QualityAgentAskStatus.CANCELLED,
        ],
        pageSize: 20,
      }),
    ]);
    const known = new Set(open.asks.map((ask) => ask.name));
    asks.value = [
      ...open.asks,
      ...history.asks.filter((ask) => !known.has(ask.name)),
    ];
    asksNextToken.value = history.nextPageToken;
  } catch {
    asks.value = [];
    asksNextToken.value = "";
  }
}

/** Pending frozen action plans wait in the same Needs you queue as asks. */
let approvalLoadSeq = 0;
async function loadActionApprovals(clearDecisionError = false) {
  const seq = ++approvalLoadSeq;
  try {
    const rows = await listQualityAgentActionApprovals(agentName.value, {
      statuses: [QualityAgentActionApprovalStatus.PENDING],
      pageSize: 50,
    });
    if (seq !== approvalLoadSeq) {
      return;
    }
    actionApprovals.value = rows;
    approvalLoadError.value = "";
    if (clearDecisionError) {
      approvalError.value = "";
    }
  } catch (err) {
    if (seq !== approvalLoadSeq) {
      return;
    }
    actionApprovals.value = [];
    approvalLoadError.value = formatError(
      err,
      "qualityAgentApprovals.loadFailed"
    );
  }
}

/**
 * Decide one frozen action plan. The RPC carries the revision read with the
 * card, so a concurrent change comes back as a conflict; the page refreshes
 * the approval, asks and agent on success and on that conflict/stale answer.
 */
async function decideActionApproval(
  approval: QualityAgentActionApproval,
  decision: "approve" | "deny"
) {
  if (approvalBusyName.value !== "") {
    return;
  }
  approvalError.value = "";
  approvalBusyName.value = approval.name;
  approvalPendingDecision.value = decision;
  try {
    const updated =
      decision === "approve"
        ? await approveQualityAgentActionApproval(
            approval.name,
            approval.revision
          )
        : await denyQualityAgentActionApproval(
            approval.name,
            approval.revision
          );
    const expected =
      decision === "approve"
        ? QualityAgentActionApprovalStatus.APPROVED
        : QualityAgentActionApprovalStatus.DENIED;
    if (updated.status !== expected) {
      approvalError.value = t("qualityAgentApprovals.noLongerPending");
      await Promise.all([loadActionApprovals(), loadAsks(), loadAgent(false)]);
      return;
    }
    notify.success(
      t(
        decision === "approve"
          ? "qualityAgentApprovals.approved"
          : "qualityAgentApprovals.denied"
      )
    );
    await Promise.all([loadActionApprovals(), loadAsks(), loadAgent(false)]);
  } catch (err) {
    if (errorCode(err) === Code.Aborted) {
      await Promise.all([loadActionApprovals(), loadAsks(), loadAgent(false)]);
      if (approvalLoadError.value === "") {
        approvalError.value = t("qualityAgentApprovals.conflict");
      }
    } else {
      approvalError.value = formatError(
        err,
        "qualityAgentApprovals.decideFailed"
      );
    }
  } finally {
    approvalBusyName.value = "";
    approvalPendingDecision.value = "";
  }
}

function approveActionApproval(approval: QualityAgentActionApproval) {
  return decideActionApproval(approval, "approve");
}

function denyActionApproval(approval: QualityAgentActionApproval) {
  return decideActionApproval(approval, "deny");
}

/** Append the next ask page without losing the cards already answered this session. */
async function loadMoreAsks() {
  if (asksNextToken.value === "" || asksLoadingMore.value) {
    return;
  }
  asksLoadingMore.value = true;
  try {
    const page = await listQualityAgentAsksPage(agentName.value, {
      statuses: [
        QualityAgentAskStatus.ANSWERED,
        QualityAgentAskStatus.RESOLVED,
        QualityAgentAskStatus.DISMISSED,
        QualityAgentAskStatus.CANCELLED,
      ],
      pageSize: 20,
      pageToken: asksNextToken.value,
    });
    const known = new Set(asks.value.map((ask) => ask.name));
    asks.value = [
      ...asks.value,
      ...page.asks.filter((ask) => !known.has(ask.name)),
    ];
    asksNextToken.value = page.nextPageToken;
  } catch (err) {
    chatError.value = formatError(err);
  } finally {
    asksLoadingMore.value = false;
  }
}

/** openCaseDetail shows one work item's story: what it is, and what the agent did. */
function openCaseDetail(workItem: QualityAgentCase) {
  caseDetailCase.value = workItem;
  caseDetailOpen.value = true;
}

/**
 * The board's one filter. A work item is only interesting while it is work, so the board opens on
 * the unfinished states; a settled, escalated or frozen item is reached by asking for it.
 */
type CaseFilter = "unclosed" | "escalated" | "frozen" | "closed" | "all";
const caseFilter = ref<CaseFilter>("unclosed");
const caseFilterOptions = computed(() => [
  { value: "unclosed", label: t("qualityAgent.casesFilterUnclosed") },
  { value: "escalated", label: t("qualityAgent.casesFilterEscalated") },
  { value: "frozen", label: t("qualityAgent.casesFilterFrozen") },
  { value: "closed", label: t("qualityAgent.casesFilterClosed") },
  { value: "all", label: t("qualityAgent.casesFilterAll") },
]);
const casesEmptyText = computed(() =>
  caseFilter.value === "unclosed"
    ? t("qualityAgent.casesEmptyOpen")
    : t("qualityAgent.casesEmpty")
);
const caseFilterStates: Record<CaseFilter, QualityAgentCaseState[]> = {
  unclosed: [
    QualityAgentCaseState.OPEN,
    QualityAgentCaseState.DIAGNOSED,
    QualityAgentCaseState.ACTED,
    QualityAgentCaseState.AWAITING_VERIFICATION,
  ],
  escalated: [QualityAgentCaseState.ESCALATED],
  frozen: [QualityAgentCaseState.FROZEN],
  closed: [QualityAgentCaseState.RESOLVED],
  all: [],
};

const caseFilterValues: CaseFilter[] = [
  "unclosed",
  "escalated",
  "frozen",
  "closed",
  "all",
];

function setCaseFilter(value: unknown) {
  if (
    typeof value !== "string" ||
    !caseFilterValues.includes(value as CaseFilter)
  ) {
    return;
  }
  caseFilter.value = value as CaseFilter;
  void loadCases();
}

/**
 * The board's reads. A filter changes faster than a page arrives, so an older answer must never
 * overwrite a newer one: the ticket is what keeps the filter and the rows describing one view.
 */
let casesRequest = 0;
const casesLoading = ref(false);
const casesNextToken = ref("");

async function loadCases(reset = true) {
  const request = ++casesRequest;
  const pageToken = reset ? "" : casesNextToken.value;
  if (reset) {
    casesNextToken.value = "";
  }
  casesLoading.value = true;
  try {
    const page = await listQualityAgentCases(
      agentName.value,
      caseFilterStates[caseFilter.value],
      { pageToken }
    );
    if (request !== casesRequest) {
      return;
    }
    cases.value = reset ? page.cases : [...cases.value, ...page.cases];
    casesNextToken.value = page.nextPageToken;
  } catch {
    if (request === casesRequest) {
      cases.value = [];
      casesNextToken.value = "";
    }
  } finally {
    if (request === casesRequest) {
      casesLoading.value = false;
    }
  }
}

function loadMoreCases() {
  void loadCases(false);
}

/** Whether a message is the structured answer to an ask, not ordinary chat. */
function isAskAnswer(message: QualityAgentSessionMessage): boolean {
  return (
    message.role === QualityAgentMessageRole.USER &&
    message.intent === QualityAgentMessageIntent.ANSWER &&
    message.replyTo.includes("/qualityAgentAsks/")
  );
}

/** Whether a message closes an ask; it must not render as ordinary chat. */
function isAskDismissal(message: QualityAgentSessionMessage): boolean {
  return (
    message.role === QualityAgentMessageRole.USER &&
    message.intent === QualityAgentMessageIntent.DISMISS &&
    message.replyTo.includes("/qualityAgentAsks/")
  );
}

/** Answer one ask through the one owner channel; the ask link is what marks it. */
async function replyToAsk(
  ask: QualityAgentAsk,
  answers: QualityAgentAnswer[]
): Promise<boolean> {
  if (busy.value || answers.length === 0) {
    return false;
  }
  busy.value = true;
  chatError.value = "";
  try {
    const created = await sendQualityAgentMessage(agentName.value, "", {
      replyTo: ask.name,
      answers,
      requestId: `ask-${ask.name.split("/").pop()}-${Date.now().toString(36)}`,
    });
    appendConversationMessage(created);
    void loadActivity();
    await loadAsks();
    notify.success(t("qualityAgent.askSent"));
    return true;
  } catch (err) {
    notify.error(formatError(err));
    await loadAsks();
    return false;
  } finally {
    busy.value = false;
  }
}

/** A dismissal is an owner message with intent=DISMISS: it closes the ask without
 * pretending the owner answered it. */
async function dismissAsk(ask: QualityAgentAsk) {
  if (busy.value) {
    return;
  }
  busy.value = true;
  try {
    const created = await sendQualityAgentMessage(
      agentName.value,
      t("qualityAgent.askDismissMessage"),
      {
        replyTo: ask.name,
        intent: QualityAgentMessageIntent.DISMISS,
        requestId: `dismiss-${ask.name.split("/").pop()}-${Date.now().toString(36)}`,
      }
    );
    appendConversationMessage(created);
    void loadActivity();
    await loadAsks();
    notify.success(t("qualityAgent.askDismissed"));
  } catch (err) {
    notify.error(formatError(err));
    await loadAsks();
  } finally {
    busy.value = false;
  }
}

/** An approval ask covers exactly one target; never widen it to the whole agent. */
async function approveAsk(ask: QualityAgentAsk) {
  const target = qualityAgentAskTargetGuid(ask);
  if (target === "") {
    notify.error(t("qualityAgent.askApproveNoTarget"));
    return;
  }
  await adoptPending(target);
}

/** Read the drafts behind an approval ask before approving them. */
function reviewAsk(ask: QualityAgentAsk) {
  const target = qualityAgentAskTargetGuid(ask);
  if (target === "") {
    return;
  }
  void router.push(qualityAgentDraftsRoute(agentName.value, target));
}

async function loadReports() {
  try {
    reports.value = await listQualityAgentReports(agentName.value);
  } catch {
    reports.value = [];
  }
}

/**
 * A report with a durable artifact opens its own page; only a legacy row that
 * carries no report id still needs the inline markdown dialog.
 */
function openPatrolReport(report: QualityAgentReport) {
  if (report.report !== "") {
    void router.push(reportRoute(report.report));
    return;
  }
  selectedReport.value = report;
  reportOpen.value = true;
}

/** Open a durable report an owner-visible assistant row delivered. */
function openPublishedReport(report: Report) {
  void router.push(reportRoute(report.name));
}

/**
 * Put the first reply the owner had not read at the top of the pane, or the
 * newest reply when they had read everything (or when the unread block is older
 * than the loaded page). Kept in place while lazily rendered content settles.
 */
async function landConversation() {
  await nextTick();
  // A conversation this browser has never opened has no previous place to resume
  // at; it opens on the newest reply like any chat.
  const watermark = conversationOpenedAtSeq.value;
  const anchor =
    watermark > 0n
      ? visibleMessages.value.find((message) => message.seq > watermark)?.seq
      : undefined;
  const element = anchor === undefined ? null : conversationElement(anchor);
  if (element) {
    await settleAtElement(element, CONVERSATION_RESUME_OFFSET_PX);
  } else {
    await settleAtLatest();
  }
  conversationLanded.value = true;
  // The landing itself can be the read gesture; doing it here rather than only in
  // the watcher keeps a scroll in the same tick from being missed.
  if (pinned.value) {
    markConversationCaughtUp();
  }
}

async function jumpToConversationLatest() {
  await scrollToLatest({ smooth: true });
}

async function send() {
  const content = composer.value.trim();
  if (content === "" || sending.value) {
    return;
  }
  // An explicit "Replying to" selection turns the text into that ask's answer. No
  // selection keeps the composer ordinary chat, so a sentence never guesses.
  if (replyAsk.value) {
    const ask = replyAsk.value;
    const answers = [
      create(QualityAgentAnswerSchema, {
        id: ask.questions[0]?.id || "q1",
        custom: content,
      }),
    ];
    if (await replyToAsk(ask, answers)) {
      composer.value = "";
      replyAskName.value = "";
    }
    return;
  }
  sending.value = true;
  chatError.value = "";
  try {
    const created = await sendQualityAgentMessage(agentName.value, content, {
      requestId: `chat-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`,
    });
    appendConversationMessage(created);
    composer.value = "";
    // Start watching for the reply before the landing window: the reply poll must
    // not wait for lazily rendered content to settle.
    schedulePoll();
    await nextTick();
    await settleAtLatest();
    void loadActivity();
  } catch (err) {
    chatError.value = formatError(err);
  } finally {
    sending.value = false;
  }
}

const ACTIVITY_FAILURES_BEFORE_FALLBACK = 3;
let activityRequest = 0;
const activityFailures = ref(0);

async function loadActivity(signal?: AbortSignal) {
  // A manual refresh and a polling round can overlap; the newest request wins, so a
  // slow older response cannot flip a fresh "thinking" back to idle.
  const request = ++activityRequest;
  try {
    const next = await getQualityAgentActivity(agentName.value, signal);
    if (request !== activityRequest) {
      return;
    }
    activityFailures.value = 0;
    activity.value = next;
  } catch (error) {
    if (signal?.aborted || request !== activityRequest) {
      return;
    }
    if (ConnectError.from(error).code === Code.Unimplemented) {
      // A backend that predates the RPC: fall back to the lifecycle badge and stop
      // polling a method that will never exist.
      fastActivityPolling.stop();
      idleActivityPolling.stop();
      activity.value = undefined;
      return;
    }
    activityFailures.value += 1;
    if (activityFailures.value >= ACTIVITY_FAILURES_BEFORE_FALLBACK) {
      // A stale "thinking" is worse than no reading: fall back to the lifecycle badge
      // rather than leaving a busy pill on screen through an outage.
      activity.value = undefined;
    }
  }
}

// Working states poll fast; idle polls slow. The two pollers are swapped by the
// watcher below because usePolling fixes its interval when it is created.
const fastActivityPolling = usePolling((signal) => loadActivity(signal), {
  intervalMs: ACTIVITY_POLL_FAST_MS,
  shouldContinue: () => agentIsActive.value && statusIsWorking.value,
  continueOnError: true,
});
const idleActivityPolling = usePolling((signal) => loadActivity(signal), {
  intervalMs: ACTIVITY_POLL_IDLE_MS,
  shouldContinue: () => agentIsActive.value && !statusIsWorking.value,
  continueOnError: true,
});
watch(
  [agentIsActive, statusIsWorking],
  ([active, working]) => {
    if (!active) {
      fastActivityPolling.stop();
      idleActivityPolling.stop();
      return;
    }
    if (working) {
      idleActivityPolling.stop();
      fastActivityPolling.start();
    } else {
      fastActivityPolling.stop();
      idleActivityPolling.start();
    }
  },
  { immediate: true }
);

/** Poll for the agent's reply after a message. One request at a time, deduped by name. */
function schedulePoll() {
  clearPoll();
  let attempts = 0;
  let inFlight = false;
  pollTimer = window.setInterval(async () => {
    if (inFlight) {
      return;
    }
    inFlight = true;
    attempts++;
    try {
      const last = messages.value.reduce(
        (max, message) => (message.seq > max ? message.seq : max),
        0n
      );
      const response = await listQualityAgentConversationMessages(
        agentName.value,
        { afterSeq: last, pageSize: 200 }
      );
      if (response.qualityAgentConversationMessages.length > 0) {
        const known = new Set(messages.value.map((message) => message.name));
        const fresh = response.qualityAgentConversationMessages.filter(
          (message) => !known.has(message.name)
        );
        if (fresh.length > 0) {
          messages.value = [...messages.value, ...fresh];
          if (pinned.value) {
            await nextTick();
            await settleAtLatest();
          }
        }
      }
    } catch {
      // Polling is best effort; the next manual refresh still shows the reply.
    } finally {
      inFlight = false;
    }
    // A model wake can take up to the session deadline; poll for five minutes.
    if (attempts >= 150) {
      clearPoll();
    }
  }, 2000);
}

function onComposerEnter(event: KeyboardEvent) {
  if (event.isComposing) {
    return;
  }
  void send();
}

function clearPoll() {
  if (pollTimer !== undefined) {
    window.clearInterval(pollTimer);
    pollTimer = undefined;
  }
}

/** The lead can withdraw or add asks without an owner action; refresh the rail so
 * a stale card cannot be answered after it has already been withdrawn. */
function startAsksPoll() {
  clearAsksPoll();
  asksPollTimer = window.setInterval(() => {
    if (!document.hidden) {
      void loadAsks();
      void loadActionApprovals(true);
    }
  }, 15000);
}

function clearAsksPoll() {
  if (asksPollTimer !== undefined) {
    window.clearInterval(asksPollTimer);
    asksPollTimer = undefined;
  }
}

async function toggleAdoption() {
  if (!agent.value) {
    return;
  }
  busy.value = true;
  try {
    const mode = adoptionEnabled.value
      ? QualityAgentAdoptionMode.OFF
      : QualityAgentAdoptionMode.PAUSED;
    agent.value = await setQualityAgentAdoption(agentName.value, mode);
    notify.success(t("qualityAgent.adoptionUpdated"));
  } catch (err) {
    notify.error(formatError(err));
  } finally {
    busy.value = false;
  }
}

/**
 * Approve the agent's pending drafts as the viewer's decision. The approval is
 * attributed to the viewer and the autonomous adoption guardrails and daily ceiling
 * do not apply; an optional target narrows it to one target.
 */
async function adoptPending(targetGuid = "") {
  if (!agent.value || busy.value) {
    return;
  }
  busy.value = true;
  try {
    const result = await adoptQualityAgentPendingSuggestions(
      agentName.value,
      targetGuid
    );
    agent.value = await getQualityAgent(agentName.value);
    await loadAsks();
    await loadSessions();
    const message = t("qualityAgent.adoptPendingSuccess", {
      adopted: result.adopted,
      skipped: result.skipped,
      failed: result.failed,
      remaining: result.remainingPending,
    });
    if (result.failed > 0) {
      notify.warning(message);
    } else {
      notify.success(message);
    }
  } catch (err) {
    notify.error(formatError(err));
  } finally {
    busy.value = false;
  }
}

async function pause() {
  busy.value = true;
  try {
    agent.value = await pauseQualityAgent(agentName.value);
    void loadActivity();
    notify.success(t("qualityAgents.paused"));
  } catch (err) {
    notify.error(formatError(err));
  } finally {
    busy.value = false;
  }
}

async function start() {
  busy.value = true;
  try {
    agent.value = await startQualityAgent(agentName.value);
    void loadActivity();
    notify.success(t("qualityAgents.started"));
  } catch (err) {
    notify.error(formatError(err));
  } finally {
    busy.value = false;
  }
}

onMounted(async () => {
  await loadAgent();
  if (agent.value) {
    const initialLoads = [
      loadConversation(),
      loadReports(),
      loadAsks(),
      loadActionApprovals(true),
      loadCases(),
      loadSessions(),
    ];
    if (agentIsActive.value) {
      initialLoads.push(loadActivity());
    }
    await Promise.all(initialLoads);
    startAsksPoll();
  }
});

onBeforeUnmount(() => {
  clearPoll();
  clearAsksPoll();
  conversationEarlierObserver?.disconnect();
  conversationEarlierObserver = undefined;
  fastActivityPolling.stop();
  idleActivityPolling.stop();
});
</script>
