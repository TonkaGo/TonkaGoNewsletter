export function init(sdk) {
  if (!sdk.SectionSubnav || !sdk.useState) {
    throw new Error("TonkaGoNewsletter requires Studio section tabs");
  }
  const sections = [
    { key: "overview", label: sdk.t("bundle.newsletter.Overview"), icon: "grid_view", route: "/admin/plugins/newsletter" },
    { key: "recipients", label: sdk.t("bundle.newsletter.Recipients"), icon: "category", route: "/admin/plugins/newsletter/recipients" },
    { key: "campaigns", label: sdk.t("bundle.newsletter.Campaigns"), icon: "mail", route: "/admin/plugins/newsletter/campaigns" },
    { key: "queue", label: sdk.t("bundle.newsletter.Queue"), icon: "history", route: "/admin/plugins/newsletter/queue" },
    { key: "settings", label: sdk.t("bundle.newsletter.Delivery"), icon: "speed", route: "/admin/plugins/newsletter/settings" },
  ];

  function NewsletterPage() {
    const [active, setActive] = sdk.useState("overview");
    const section = sections.find((item) => item.key === active);
    return sdk.h(sdk.Fragment, null,
      sdk.h(sdk.SectionSubnav, {
        items: sections, activeKey: active, onSelect: setActive,
        ariaLabel: sdk.t("bundle.newsletter.Newsletter"), controlsId: "newsletter-section-panel",
      }),
      sdk.h("div", { id: "newsletter-section-panel", role: "tabpanel" },
        sdk.h("iframe", {
          title: section.label, src: section.route,
          sandbox: "allow-same-origin allow-scripts allow-forms allow-downloads",
          style: { width: "100%", minHeight: "65vh", border: 0 },
        })),
    );
  }

  sdk.registerTab({ kind: "newsletter-admin", title: sdk.t("bundle.newsletter.Newsletter"), render: () => sdk.h(NewsletterPage) });
  sdk.registerNav({
    key: "newsletter-admin", label: sdk.t("bundle.newsletter.Newsletter"), icon: "mail",
    module: "newsletter-admin", group: "communication", replacesPlugin: "newsletter", sidebar: true,
  });
}
