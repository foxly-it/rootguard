import { Link } from "react-router";
import {
  Archive,
  CheckCircle2,
  Cpu,
  Download,
  FileText,
  LoaderCircle,
  Lock,
  RefreshCw,
  RotateCcw,
  ServerCog,
  ShieldCheck,
  PanelsTopLeft,
  Trash2,
} from "lucide-react";
import { type ServiceInfo, type UpdateHistoryEntry } from "../api/client";
import "../styles/stack.css";
import { useI18n } from "../i18n";
import { useStackData } from "../hooks/useStackData";
import { formatBytes } from "../utils/format";
import { healthLabel, runtimeTone, type Translate } from "../utils/serviceHealth";

export default function Stack() {
  const { locale, t, formatDate } = useI18n();
  const {
    updates,
    controlPlane,
    updaterUpdate,
    cleanup,
    runningCleanup,
    services,
    error,
    busy,
    available,
    history,
    updaterRuntime,
    updaterService,
    attestationProxyService,
    startCheck,
    startControlPlaneUpdate,
    startSelfUpdate,
    startUpdate,
    refreshCleanupPreview,
    startManualCleanup,
    control,
  } = useStackData();
  const dockerProxyRuntime = services.find((runtime) => runtime.name === "docker-proxy");
  // Core answering while the proxy has no container at all means Core still
  // holds the Docker socket itself: an installation set up with 1.0.0 or
  // 1.0.1 that only ever self-updated, which never changes the Compose
  // topology. A proxy that existed but stopped would leave Core unable to
  // inspect anything, so this can't be confused with an outage.
  const legacyDockerTopology = Boolean(
    dockerProxyRuntime && !dockerProxyRuntime.image && services.some((runtime) => runtime.name === "core" && runtime.image),
  );

  return (
    <div className="stack-page">
      <section className="stack-hero">
        <div>
          <span className="stack-eyebrow">CONTROLLED LIFECYCLE</span>
          <h1>{t("stack.title")}</h1>
          <p>{t("stack.intro")}</p>
        </div>
        <button type="button" className="rg-button rg-button-primary stack-check-button" disabled={busy} onClick={startCheck}>
          {updates?.state === "checking" ? <LoaderCircle className="spin" size={17} /> : <RefreshCw size={17} />}
          {updates?.state === "checking" ? t("stack.checking") : t("stack.check")}
        </button>
      </section>

      {error && <div className="stack-feedback error" role="alert">{error}</div>}
      {updates && (
        <div className={`stack-feedback ${updates.state === "failed" ? "error" : busy ? "working" : "success"}`}>
          {busy && <LoaderCircle className="spin" size={17} />}
          {!busy && updates.state !== "failed" && <CheckCircle2 size={17} />}
          <span>{updates.message}</span>
        </div>
      )}
      {updates?.persist_error && (
        <div className="stack-feedback warning" role="alert">
          <span>
            {t("stack.persistError", {
              message: updates.persist_error,
              time: updates.persist_error_at ? formatDate(updates.persist_error_at) : "–",
            })}
          </span>
        </div>
      )}

      <section className="stack-summary">
        <Summary icon={<ServerCog />} label={t("stack.managed")} value={t("stack.runningCount", { count: services.filter((s) => s.status === "running").length, total: services.length })} />
        <Summary icon={<Download />} label={t("stack.available")} value={available ? t("stack.found", { count: available }) : t("stack.none")} />
        <Summary icon={<Archive />} label={t("stack.protection")} value={t("stack.backup")} />
        <Summary icon={<RotateCcw />} label={t("stack.failure")} value={t("stack.rollback")} />
      </section>

      {controlPlane && (
        <section className="control-plane-panel">
          <div className="control-plane-heading">
            <div>
              <span className="stack-eyebrow">{t("stack.controlPlaneEyebrow")}</span>
              <h2>{t("stack.controlPlaneTitle")}</h2>
              <p>{t("stack.controlPlaneIntro")}</p>
            </div>
            <button
              type="button"
              className="rg-button rg-button-primary stack-check-button"
              disabled={busy || !controlPlane.services.some((service) => service.update_available)}
              onClick={startControlPlaneUpdate}
            >
              {controlPlane.state === "updating" ? <LoaderCircle className="spin" size={17} /> : <Download size={17} />}
              {controlPlane.state === "updating" ? t("stack.controlPlaneUpdating") : t("stack.controlPlaneInstall")}
            </button>
          </div>
          <div className={`control-plane-status ${controlPlane.state}`}>
            {controlPlane.state === "checking" || controlPlane.state === "updating"
              ? <LoaderCircle className="spin" size={15} />
              : <ShieldCheck size={15} />}
            <span>{controlPlane.message}</span>
          </div>
          <div className="control-plane-services">
            {controlPlane.services.map((service) => (
              <ControlPlaneService
                key={service.name}
                icon={service.name === "core" ? <Cpu /> : <PanelsTopLeft />}
                name={service.display_name}
                updateLabel={service.update_available ? t("stack.update") : service.checked_at ? t("stack.current") : t("stack.unchecked")}
                updateAvailable={service.update_available}
                runtime={services.find((runtime) => runtime.name === service.name)}
                fallbackImage={service.current_image}
                t={t}
              />
            ))}
            {/* Both cards below share one status object (updaterUpdate) and
                therefore one `state === "updating"` gate - the two
                services live on one Core-side manager/mutex now (see the
                module-level comment on the imports above) precisely so
                they can never run their compose swap concurrently. Using
                the same shared state for both cards' `updating` prop
                mirrors that at the UI layer too: starting either one
                disables *both* buttons, not just its own. */}
            {updaterRuntime && updaterService && (
              <ControlPlaneService
                icon={<ServerCog />}
                name={updaterRuntime.displayName}
                updateLabel={updaterService.update_available ? t("stack.update") : updaterService.checked_at ? t("stack.current") : t("stack.unchecked")}
                updateAvailable={updaterService.update_available}
                runtime={updaterRuntime}
                fallbackImage={updaterService.current_image}
                onUpdate={() => startSelfUpdate("updater")}
                updating={updaterUpdate?.state === "updating"}
                t={t}
              />
            )}
            {attestationProxyService && (
              <ControlPlaneService
                icon={<ShieldCheck />}
                name={t("stack.attestationProxyName")}
                updateLabel={attestationProxyService.update_available ? t("stack.update") : attestationProxyService.checked_at ? t("stack.current") : t("stack.unchecked")}
                updateAvailable={attestationProxyService.update_available}
                runtime={services.find((runtime) => runtime.name === "attestation-proxy")}
                fallbackImage={attestationProxyService.current_image}
                onUpdate={() => startSelfUpdate("attestation-proxy")}
                updating={updaterUpdate?.state === "updating"}
                t={t}
              />
            )}
            {dockerProxyRuntime && !legacyDockerTopology && (
              <ControlPlaneService
                icon={<Lock />}
                name={t("stack.dockerProxyName")}
                updateLabel={t("stack.dockerProxyManual")}
                runtime={dockerProxyRuntime}
                t={t}
              />
            )}
          </div>
          {legacyDockerTopology && (
            <div className="stack-feedback warning" role="status">
              <span>
                {t("stack.dockerProxyLegacy")}{" "}
                <a href={t("stack.dockerProxyDocsUrl")} target="_blank" rel="noreferrer">{t("stack.dockerProxyDocsLink")}</a>
              </span>
            </div>
          )}
          <p className="control-plane-note"><RotateCcw size={15} /> {t("stack.controlPlaneRollback")}</p>
        </section>
      )}

      <section className="stack-services">
        {updates?.services.map((service) => {
          const runtime = services.find((item) => item.name === service.name);
          const active = updates.active_service === service.name;
          return (
            <article className="stack-service-card" key={service.name}>
              <div className="stack-card-heading">
                <div>
                  <span className={`stack-runtime ${runtime?.status === "running" ? "running" : ""}`}>
                    {runtime?.status === "running" ? t("stack.running") : t("stack.stopped")}
                  </span>
                  <h2>{service.display_name}</h2>
                </div>
                <span className={`stack-update-badge ${service.update_available ? "available" : ""}`}>
                  {active ? t("stack.working") : service.update_available ? t("stack.update") : service.checked_at ? t("stack.current") : t("stack.unchecked")}
                </span>
              </div>

              <div className={`stack-runtime-explainer ${runtimeTone(runtime)}`}>
                <strong>{runtimeHeadline(runtime, t)}</strong>
                <p>{runtimeGuidance(runtime, t)}</p>
              </div>

              <dl className="stack-runtime-data">
                <div><dt>{t("stack.version")}</dt><dd>{runtime?.version || imageVersion(runtime?.image)}</dd></div>
                <div><dt>{t("stack.health")}</dt><dd>{healthLabel(runtime, t)}</dd></div>
                <div><dt>{t("stack.started")}</dt><dd>{runtime?.startedAt ? formatDate(runtime.startedAt) : "–"}</dd></div>
                <div><dt>{t("stack.restarts")}</dt><dd>{runtime?.restartCount ?? 0}</dd></div>
                <div><dt>{t("stack.publishedPorts")}</dt><dd>{runtime?.ports?.length ? runtime.ports.join(", ") : t("stack.noPublishedPorts")}</dd></div>
              </dl>

              <details className="stack-technical-details">
                <summary>{t("stack.technicalDetails")}</summary>
                <dl className="stack-image-data">
                <div><dt>{t("stack.runningImage")}</dt><dd>{runtime?.image || service.current_image || "–"}</dd></div>
                <div><dt>{t("stack.target")}</dt><dd>{service.target_image}</dd></div>
                <div><dt>{t("stack.imageId")}</dt><dd>{shortID(runtime?.imageId || service.current_id)}</dd></div>
                <div><dt>{t("stack.revision")}</dt><dd>{shortID(runtime?.revision)}</dd></div>
                <div><dt>{t("stack.imageMode")}</dt><dd>{runtime?.immutable ? t("stack.immutable") : t("stack.mutable")}</dd></div>
                <div><dt>{t("stack.releaseMetadata")}</dt><dd>{t(`stack.metadata.${runtime?.metadata || "unavailable"}`)}</dd></div>
                <div><dt>{t("stack.attestation")}</dt><dd><AttestationBadge service={runtime} t={t} /></dd></div>
                {runtime?.attestedAt && <div><dt>{t("stack.attestationChecked")}</dt><dd>{formatDate(runtime.attestedAt)}</dd></div>}
                <div><dt>{t("stack.lastCheck")}</dt><dd>{service.checked_at && !service.checked_at.startsWith("0001-") ? formatDate(service.checked_at) : t("stack.neverChecked")}</dd></div>
                </dl>
              </details>

              {service.error && <p className="stack-service-error" role="alert">{service.error}</p>}

              <div className="stack-card-actions">
                <button className="rg-button rg-button-primary" type="button" disabled={busy || !service.update_available} onClick={() => startUpdate(service)}>
                  <Download size={15} /> {t("stack.install")}
                </button>
                <button className="rg-button rg-button-secondary" type="button" disabled={busy} onClick={() => control(service.name, "restart")}>{t("common.restart")}</button>
                <button type="button" className="rg-button rg-button-secondary quiet" disabled={busy} onClick={() => control(service.name, runtime?.status === "running" ? "stop" : "start")}>
                  {runtime?.status === "running" ? t("common.stop") : t("common.start")}
                </button>
                <Link className="rg-button rg-button-secondary quiet" to={`/logs?service=${service.name}`}>
                  <FileText size={15} />
                  {t("stack.showLogs")}
                </Link>
              </div>
            </article>
          );
        })}
      </section>
      <section className="stack-history">
        <div className="stack-history-heading">
          <div>
            <span className="stack-eyebrow">{t("stack.historyEyebrow")}</span>
            <h2>{t("stack.historyTitle")}</h2>
          </div>
          <p>{t("stack.historyIntro")}</p>
        </div>
        {history.length ? (
          <div className="stack-history-list">
            {history.map((entry, index) => (
              <HistoryRow key={`${entry.created_at}-${entry.scope}-${index}`} entry={entry} scope={entry.scope} formatDate={formatDate} t={t} />
            ))}
          </div>
        ) : <p className="stack-history-empty">{t("stack.historyEmpty")}</p>}
      </section>

      <section className="manual-cleanup-panel maintenance-panel">
        <div className="manual-cleanup-heading">
          <span><Trash2 size={19} /></span>
          <div><span className="stack-eyebrow">{t("stack.cleanupEyebrow")}</span><h2>{t("stack.cleanupTitle")}</h2><p>{t("stack.cleanupIntro")}</p></div>
          {cleanup && <strong>{formatBytes(cleanup.estimated_bytes, locale)}<small>{t("stack.cleanupEstimate")}</small></strong>}
        </div>
        {!cleanup ? (
          <div className="maintenance-preview-closed"><p>{t("stack.cleanupOnDemand")}</p><button className="rg-button rg-button-secondary" type="button" disabled={busy} onClick={refreshCleanupPreview}><Trash2 size={15} /> {t("stack.cleanupPreview")}</button></div>
        ) : <>
          {cleanup.resources.length ? <div className="manual-cleanup-list">{cleanup.resources.map((resource) => <article key={`${resource.kind}-${resource.id}`}><span>{t(`stack.cleanupKind.${resource.kind}`)}</span><code title={resource.id}>{resource.kind === "image" ? shortID(resource.id) : resource.id}</code><strong>{formatBytes(resource.estimated_bytes, locale)}</strong></article>)}</div> : <p className="manual-cleanup-empty">{t("stack.cleanupEmpty")}</p>}
          {!!cleanup.skipped?.length && <p className="manual-cleanup-note">{t("stack.cleanupProtected", { count: cleanup.skipped.length })}</p>}
          <div className="manual-cleanup-actions"><button className="rg-button rg-button-secondary" type="button" disabled={busy || runningCleanup} onClick={refreshCleanupPreview}><RefreshCw size={15} /> {t("stack.cleanupRefresh")}</button><button className="rg-button rg-button-danger" type="button" disabled={busy || runningCleanup || !cleanup.resources.length} onClick={startManualCleanup}>{runningCleanup ? <LoaderCircle className="spin" size={15} /> : <Trash2 size={15} />} {t("stack.cleanupRun")}</button></div>
        </>}
      </section>

      <section className="stack-safety">
        <ShieldCheck size={23} />
        <div>
          <strong>{t("stack.safetyTitle")}</strong>
          <p>{t("stack.safetyText")}</p>
        </div>
      </section>
    </div>
  );
}

function HistoryRow({
  entry,
  scope,
  formatDate,
  t,
}: {
  entry: UpdateHistoryEntry;
  scope: string;
  formatDate: (value: string) => string;
  t: Translate;
}) {
  const removed = (entry.cleanup?.removed_images?.length ?? 0) + (entry.cleanup?.removed_volumes?.length ?? 0);
  const skipped = entry.cleanup?.skipped?.length ?? 0;
  return (
    <article>
      <span className={`stack-history-state ${entry.outcome}`}>{t(`stack.outcome.${entry.outcome}`)}</span>
      <div>
        <strong>{scope}</strong>
        <p>{entry.message}</p>
        <small>
          {removed
            ? t("stack.cleanupRemoved", { count: removed })
            : skipped
              ? t("stack.cleanupSkipped", { count: skipped })
              : t("stack.cleanupNoop")}
        </small>
      </div>
      <time dateTime={entry.created_at}>{formatDate(entry.created_at)}</time>
    </article>
  );
}

function Summary({ icon, label, value }: { icon: React.ReactNode; label: string; value: string }) {
  return <article><span>{icon}</span><div><small>{label}</small><strong>{value}</strong></div></article>;
}

function ControlPlaneService({
  icon,
  name,
  updateLabel,
  updateAvailable = false,
  runtime,
  fallbackImage,
  onUpdate,
  updating = false,
  t,
}: {
  icon: React.ReactNode;
  name: string;
  updateLabel: string;
  updateAvailable?: boolean;
  runtime?: ServiceInfo;
  fallbackImage?: string;
  onUpdate?: () => void;
  updating?: boolean;
  t: Translate;
}) {
  return (
    <article>
      <span>{icon}</span>
      <div>
        <strong>{name}</strong>
        <small>{runtime?.image || fallbackImage || t("stack.notInspected")}</small>
        <div className="control-plane-metadata">
          <span>{runtime?.version || imageVersion(runtime?.image)}</span>
          <span className={runtime?.immutable ? "trusted" : "attention"}>
            {runtime?.immutable ? t("stack.immutableShort") : t("stack.mutableShort")}
          </span>
          <span className={runtime?.metadata === "complete" ? "trusted" : "attention"}>
            {t(`stack.metadata.${runtime?.metadata || "unavailable"}`)}
          </span>
          <AttestationBadge service={runtime} t={t} compact />
        </div>
      </div>
      {onUpdate ? (
        <button
          type="button"
          className="rg-button rg-button-secondary stack-service-update-button"
          disabled={!updateAvailable || updating}
          onClick={onUpdate}
        >
          {updating ? <LoaderCircle className="spin" size={15} /> : <Download size={15} />}
          {updateLabel}
        </button>
      ) : (
        <em className={updateAvailable ? "available" : ""}>{updateLabel}</em>
      )}
    </article>
  );
}

function AttestationBadge({ service, t, compact = false }: { service?: ServiceInfo; t: Translate; compact?: boolean }) {
  const status = service?.attestation || "unavailable";
  const tone = status === "verified" ? "trusted" : status === "failed" ? "danger" : status === "not_applicable" ? "neutral" : "attention";
  return (
    <span className={`attestation-badge ${tone}`} title={t(`stack.attestationHelp.${status}`)}>
      <ShieldCheck size={compact ? 11 : 13} /> {t(`stack.attestation.${status}`)}
    </span>
  );
}

function shortID(value?: string) {
  if (!value) return "–";
  return value.replace("sha256:", "").slice(0, 12);
}


function runtimeHeadline(service: ServiceInfo | undefined, t: Translate) {
  if (!service || service.status !== "running") return t("stack.runtimeStoppedTitle");
  if (service.health === "unhealthy") return t("stack.runtimeUnhealthyTitle");
  if (service.health === "starting") return t("stack.runtimeStartingTitle");
  if (service.health === "not_configured") return t("stack.runtimeNoHealthcheckTitle");
  if (service.health === "unknown") return t("stack.runtimeUnknownTitle");
  return t("stack.runtimeHealthyTitle");
}

function runtimeGuidance(service: ServiceInfo | undefined, t: Translate) {
  if (!service || service.status !== "running") return t("stack.runtimeStoppedText");
  if (service.health === "unhealthy") return t("stack.runtimeUnhealthyText");
  if (service.health === "starting") return t("stack.runtimeStartingText");
  if (service.health === "not_configured") return t("stack.runtimeNoHealthcheckText");
  if (service.health === "unknown") return t("stack.runtimeUnknownText");
  return t("stack.runtimeHealthyText");
}

function imageVersion(image?: string) {
  if (!image) return "–";
  const digest = image.indexOf("@");
  if (digest >= 0) return image.slice(digest + 1, digest + 20);
  const slash = image.lastIndexOf("/");
  const colon = image.lastIndexOf(":");
  return colon > slash ? image.slice(colon + 1) : "latest";
}
