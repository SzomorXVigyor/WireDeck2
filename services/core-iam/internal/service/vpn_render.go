package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
)

type VPNPeerConfigDownload struct {
	PeerID      uuid.UUID `json:"peerId"`
	PeerName    string    `json:"peerName"`
	PeerType    string    `json:"peerType"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"contentType"`
	Format      string    `json:"format"` // wg_conf | mikrotik_rsc
	Content     string    `json:"content"`
}

// RenderVPNPeerConfig enforces strict RBAC and reproduces the peer's .conf or MikroTik .rsc on demand.
func (s *IAMService) RenderVPNPeerConfig(ctx context.Context, siteID, peerID uuid.UUID, isPlatformAdmin bool) (*VPNPeerConfigDownload, error) {
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return nil, err
	}
	peer := new(models.SiteVPNPeer)
	if err := s.db.NewSelect().Model(peer).Where("id = ? AND site_id = ?", peerID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if peer.IsSystem && !isPlatformAdmin {
		// Return 404 (not 403) so Site Operators cannot enumerate hidden system peer UUIDs
		return nil, ErrNotFound
	}
	if peer.PeerType == wireguard.PeerTypeSystemRelay {
		return nil, ErrForbidden
	}

	secrets, err := s.decryptPeerSecrets(peer.SecretsEncrypted)
	if err != nil {
		return nil, err
	}
	return s.renderPeerConfigObject(ctx, srv, node, peer, secrets)
}

func peerConfigFileSlug(peer *models.SiteVPNPeer, siteName string) string {
	name := peer.Name
	if peer.PeerType == wireguard.PeerTypeUser {
		name = siteName
	}
	if slug := sanitizeSlug(name); slug != "" {
		return slug
	}
	return "endpoint"
}

func (s *IAMService) renderPeerConfigObject(ctx context.Context, srv *models.SiteVPNServer, node *models.VPNNode, peer *models.SiteVPNPeer, secrets models.VPNPeerSecrets) (*VPNPeerConfigDownload, error) {
	subnet16, err := netip.ParsePrefix(srv.SubnetCIDR)
	if err != nil {
		return nil, err
	}
	siteName := ""
	if peer.PeerType == wireguard.PeerTypeUser {
		if err := s.db.NewSelect().Table("sites").Column("name").Where("id = ?", srv.SiteID).Scan(ctx, &siteName); err != nil {
			return nil, err
		}
	}
	fileSlug := peerConfigFileSlug(peer, siteName)

	if peerUsesMikrotikRSC(*peer) {
		// Extra WG interface (child of a router): render standalone WG interface .rsc snippet
		if peer.ParentPeerID != nil {
			idx := 1
			if peer.WgInterfaceIndex != nil && *peer.WgInterfaceIndex >= 1 {
				idx = *peer.WgInterfaceIndex
			}
			rsc, err := wireguard.RenderMikrotikWireguardInterface(wireguard.MikrotikWireguardInterface{
				Index:           idx,
				PrivateKey:      secrets.PrivateKey,
				ServerPublicKey: srv.PublicKey,
				PresharedKey:    secrets.PresharedKey,
				EndpointHost:    node.PublicHost,
				EndpointPort:    srv.ListenPort,
				PeerIP:          peer.AssignedIP,
				MTU:             srv.MTU,
			})
			if err != nil {
				return nil, err
			}
			return &VPNPeerConfigDownload{
				PeerID:      peer.ID,
				PeerName:    peer.Name,
				PeerType:    peer.PeerType,
				Filename:    fileSlug + ".rsc",
				ContentType: "text/plain; charset=utf-8",
				Format:      "mikrotik_rsc",
				Content:     rsc,
			}, nil
		}

		// Full MikroTik RouterOS config: board + base + password + wg1 + all child wgN interfaces + service access
		if err := s.ensureRouterServicePassword(ctx, peer, &secrets); err != nil {
			return nil, fmt.Errorf("prepare router service account: %w", err)
		}
		tplKey := ""
		if peer.DeviceTemplateKey != nil {
			tplKey = *peer.DeviceTemplateKey
		}
		primaryIdx := 1
		if peer.WgInterfaceIndex != nil && *peer.WgInterfaceIndex >= 1 {
			primaryIdx = *peer.WgInterfaceIndex
		}
		ifaces := []wireguard.MikrotikWireguardInterface{
			{
				Index:           primaryIdx,
				PrivateKey:      secrets.PrivateKey,
				ServerPublicKey: srv.PublicKey,
				PresharedKey:    secrets.PresharedKey,
				EndpointHost:    node.PublicHost,
				EndpointPort:    srv.ListenPort,
				PeerIP:          peer.AssignedIP,
				MTU:             srv.MTU,
			},
		}

		var children []models.SiteVPNPeer
		if err := s.db.NewSelect().Model(&children).
			Where("parent_peer_id = ?", peer.ID).
			Order("wg_interface_index ASC", "created_at ASC").
			Scan(ctx); err != nil {
			return nil, fmt.Errorf("load child wireguard interfaces: %w", err)
		}
		for i, ch := range children {
			chSec, err := s.decryptPeerSecrets(ch.SecretsEncrypted)
			if err != nil {
				return nil, fmt.Errorf("decrypt child interface %s secrets: %w", ch.ID, err)
			}
			idx := primaryIdx + i + 1
			if ch.WgInterfaceIndex != nil && *ch.WgInterfaceIndex >= 1 {
				idx = *ch.WgInterfaceIndex
			}
			ifaces = append(ifaces, wireguard.MikrotikWireguardInterface{
				Index:           idx,
				PrivateKey:      chSec.PrivateKey,
				ServerPublicKey: srv.PublicKey,
				PresharedKey:    chSec.PresharedKey,
				EndpointHost:    node.PublicHost,
				EndpointPort:    srv.ListenPort,
				PeerIP:          ch.AssignedIP,
				MTU:             srv.MTU,
			})
		}

		rsc, err := wireguard.RenderMikrotikRouterConfig(wireguard.MikrotikRouterRenderParams{
			TemplateKey:      tplKey,
			AdminPassword:    secrets.AdminPassword,
			Interfaces:       ifaces,
			ServicePassword:  secrets.ServicePassword,
			ServiceAllowedIP: wireguard.SystemRelayIP(subnet16).String(),
			Settings:         peer.DeviceSettings,
		})
		if err != nil {
			return nil, err
		}
		return &VPNPeerConfigDownload{
			PeerID:      peer.ID,
			PeerName:    peer.Name,
			PeerType:    peer.PeerType,
			Filename:    fileSlug + ".rsc",
			ContentType: "text/plain; charset=utf-8",
			Format:      "mikrotik_rsc",
			Content:     rsc,
		}, nil
	}

	allowed := []string{subnet16.Masked().String()}
	conf := wireguard.BuildClientConfig(wireguard.ClientConfigParams{
		PrivateKey:          secrets.PrivateKey,
		AddressIP:           peer.AssignedIP,
		MTU:                 srv.MTU,
		ServerPublicKey:     srv.PublicKey,
		PresharedKey:        secrets.PresharedKey,
		EndpointHost:        node.PublicHost,
		EndpointPort:        srv.ListenPort,
		AllowedIPs:          allowed,
		PersistentKeepalive: 25,
	})
	return &VPNPeerConfigDownload{
		PeerID:      peer.ID,
		PeerName:    peer.Name,
		PeerType:    peer.PeerType,
		Filename:    fileSlug + ".conf",
		ContentType: "text/plain; charset=utf-8",
		Format:      "wg_conf",
		Content:     conf,
	}, nil
}

// ensureRouterServicePassword generates and stores the RouterOS REST service password on first config render.
// Locks and re-reads the peer row inside a transaction so concurrent key rotations cannot be overwritten
// with stale secrets from an earlier unlocked read.
func (s *IAMService) ensureRouterServicePassword(ctx context.Context, peer *models.SiteVPNPeer, sec *models.VPNPeerSecrets) error {
	if sec.ServicePassword != "" {
		return nil
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		fresh := new(models.SiteVPNPeer)
		if err := tx.NewSelect().Model(fresh).Where("id = ?", peer.ID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		freshSec, err := s.decryptPeerSecrets(fresh.SecretsEncrypted)
		if err != nil {
			return err
		}
		if freshSec.ServicePassword == "" {
			raw, _, err := wcrypto.GenerateToken(32)
			if err != nil {
				return err
			}
			freshSec.ServicePassword = raw
			enc, err := s.encryptPeerSecrets(freshSec)
			if err != nil {
				return err
			}
			fresh.SecretsEncrypted = enc
			if _, err := tx.NewUpdate().Model(fresh).Column("secrets_encrypted").WherePK().Exec(ctx); err != nil {
				return err
			}
		}
		*peer = *fresh
		*sec = freshSec
		return nil
	})
}

// refreshSystemRelayConf regenerates and syncs the site's WireRelay client config for a Managed site
// (called when SYSTEM_RELAY keys are rotated or a VPN orchestrator's access_host changes).
func (s *IAMService) refreshSystemRelayConf(ctx context.Context, siteID uuid.UUID) error {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		return err
	}
	srv, node, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return err
	}
	relayPeer := new(models.SiteVPNPeer)
	if err := s.db.NewSelect().Model(relayPeer).
		Where("vpn_server_id = ? AND peer_type = ?", srv.ID, wireguard.PeerTypeSystemRelay).
		Scan(ctx); err != nil {
		return err
	}
	secrets, err := s.decryptPeerSecrets(relayPeer.SecretsEncrypted)
	if err != nil {
		return err
	}
	subnet16, err := netip.ParsePrefix(srv.SubnetCIDR)
	if err != nil {
		return err
	}
	deviceCIDRs, err := wireguard.DeviceRangeCIDRs(subnet16)
	if err != nil {
		return err
	}
	var tunnelNode *models.VPNNode
	tn := new(models.VPNNode)
	if err := s.db.NewSelect().Model(tn).Where("id = ?", site.TunnelNodeID).Scan(ctx); err == nil {
		tunnelNode = tn
	}
	epHost, epPort := relayEndpointForNodes(node, tunnelNode, siteID, srv.ListenPort)
	confText := wireguard.BuildClientConfig(wireguard.ClientConfigParams{
		PrivateKey:          secrets.PrivateKey,
		AddressIP:           relayPeer.AssignedIP,
		MTU:                 srv.MTU,
		ServerPublicKey:     srv.PublicKey,
		PresharedKey:        secrets.PresharedKey,
		EndpointHost:        epHost,
		EndpointPort:        epPort,
		AllowedIPs:          deviceCIDRs,
		PersistentKeepalive: 25,
	})
	encConf, err := s.wgCipher.Encrypt([]byte(confText))
	if err != nil {
		return err
	}
	site.WireguardConfEncrypted = encConf
	site.WireguardMeta.ClientPublicKey = relayPeer.PublicKey
	site.WireguardMeta.EndpointHost = node.PublicHost
	site.WireguardMeta.EndpointPort = srv.ListenPort
	site.WireguardMeta.ConfFingerprint = wireguard.ConfFingerprint(confText)
	site.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(site).Column("wireguard_conf_encrypted", "wireguard_meta", "updated_at").WherePK().Exec(ctx); err != nil {
		return err
	}
	s.invalidateSiteCache(ctx, siteID)
	if site.IsActive {
		return s.syncRunner(ctx, site, confText)
	}
	return nil
}

type vpnPeerWithSecrets struct {
	Peer    models.SiteVPNPeer
	Secrets models.VPNPeerSecrets
}

// vpnPayloadBuildFailed logs a failed server payload build (the live push is skipped) and returns the warning for
// the response; the node's periodic desired-state pull still converges.
func vpnPayloadBuildFailed(siteID uuid.UUID, nodeName string, err error) string {
	slog.Warn("vpn_build_payload_failed", "site_id", siteID, "node", nodeName, "error", err)
	return fmt.Sprintf("Saved, but the change could not be pushed to node %s right now. It will sync automatically.", nodeName)
}

func (s *IAMService) buildFullVPNServerPayload(ctx context.Context, srv *models.SiteVPNServer) (internalclient.VPNServerConfPayload, error) {
	srvPrivBytes, err := s.wgCipher.Decrypt(srv.PrivateKeyEncrypted)
	if err != nil {
		return internalclient.VPNServerConfPayload{}, fmt.Errorf("decrypt vpn server key: %w", err)
	}
	var peers []models.SiteVPNPeer
	if err := s.db.NewSelect().Model(&peers).
		Where("vpn_server_id = ? AND is_enabled = TRUE", srv.ID).
		Order("assigned_ip ASC").
		Scan(ctx); err != nil {
		return internalclient.VPNServerConfPayload{}, err
	}
	withSec := make([]vpnPeerWithSecrets, 0, len(peers))
	for _, p := range peers {
		sec, err := s.decryptPeerSecrets(p.SecretsEncrypted)
		if err != nil {
			return internalclient.VPNServerConfPayload{}, fmt.Errorf("decrypt peer %s secrets: %w", p.ID, err)
		}
		withSec = append(withSec, vpnPeerWithSecrets{Peer: p, Secrets: sec})
	}
	return buildVPNServerConfPayload(srv, string(srvPrivBytes), withSec), nil
}

// buildVPNServerConfPayload constructs the canonical WireGate sync payload from enabled peers sorted by public key
// and attaches a deterministic DesiredHash for drift detection.
func buildVPNServerConfPayload(srv *models.SiteVPNServer, srvPriv string, enabledPeers []vpnPeerWithSecrets) internalclient.VPNServerConfPayload {
	desired := "STOPPED"
	if srv.IsActive {
		desired = "RUNNING"
	}
	subnet16, _ := netip.ParsePrefix(srv.SubnetCIDR)
	relayIP := wireguard.SystemRelayIP(subnet16).String()

	peerSpecs := make([]internalclient.VPNPeerSyncSpec, 0, len(enabledPeers))
	for _, item := range enabledPeers {
		if !item.Peer.IsEnabled {
			continue
		}
		peerSpecs = append(peerSpecs, internalclient.VPNPeerSyncSpec{
			PublicKey:    item.Peer.PublicKey,
			PresharedKey: item.Secrets.PresharedKey,
			AllowedIPs:   []string{item.Peer.AssignedIP + "/32"},
		})
	}
	sort.Slice(peerSpecs, func(i, j int) bool {
		return peerSpecs[i].PublicKey < peerSpecs[j].PublicKey
	})

	payload := internalclient.VPNServerConfPayload{
		SiteID:        srv.SiteID,
		DesiredState:  desired,
		ListenPort:    srv.ListenPort,
		SubnetCIDR:    srv.SubnetCIDR,
		ServerIP:      srv.ServerIP,
		SystemRelayIP: relayIP,
		MTU:           srv.MTU,
		PrivateKey:    srvPriv,
		PublicKey:     srv.PublicKey,
		Peers:         peerSpecs,
	}
	payload.DesiredHash = computeVPNDesiredHash(payload)
	return payload
}

// computeVPNDesiredHash hashes server parameters and sorted peer specs so orchestrators skip redundant WireGate reloads.
func computeVPNDesiredHash(p internalclient.VPNServerConfPayload) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%d|%s|%s|%d|%s", p.SiteID, p.DesiredState, p.ListenPort, p.SubnetCIDR, p.ServerIP, p.MTU, p.PublicKey)
	for _, peer := range p.Peers {
		fmt.Fprintf(h, "|%s:%s:%s", peer.PublicKey, peer.PresharedKey, strings.Join(peer.AllowedIPs, ","))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *IAMService) encryptPeerSecrets(sec models.VPNPeerSecrets) ([]byte, error) {
	b, err := json.Marshal(sec)
	if err != nil {
		return nil, err
	}
	return s.wgCipher.Encrypt(b)
}

func (s *IAMService) decryptPeerSecrets(enc []byte) (models.VPNPeerSecrets, error) {
	plain, err := s.wgCipher.Decrypt(enc)
	if err != nil {
		return models.VPNPeerSecrets{}, err
	}
	var sec models.VPNPeerSecrets
	if err := json.Unmarshal(plain, &sec); err != nil {
		return models.VPNPeerSecrets{}, err
	}
	return sec, nil
}
